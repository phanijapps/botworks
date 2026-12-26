# einohand-engine

## Purpose

A second engine under `engines/` (the chess-engine model: different inner
workings, one protocol), built from scratch on Eino with the first engine as
its reference: one `bash` schema for every run, a command whose first token
is `karta` mediated onto the engine's tool seam under the inner capability
name — so hooks and allowlists hold as they do on the per-tool surface —
durable-first rows and events in the contract's existing kinds, and the
engine-contract suite as its gate. This change adds the seam's
requirements; the shell, skill discovery, the context view, delegation
threads and selectability are later changes.

## ADDED Requirements

### Requirement: einohand is a separate engine behind the seam

The system SHALL provide a second engine, `einohand`, in the package
`engines/einohand` (its own module, `zbot/engine/einohand` — the `engines`
capability's rules apply), implementing `zh/domain.AgentEngine`: `Name`
SHALL return `einohand`; `RunGoal` SHALL start a run that outlives the
caller's request, stream durable-first timeline events, and close its
channel exactly once with the run's terminal frame last; `Cancel` SHALL be
idempotent and SHALL stop the model call, the tool call and the stream;
`IsLive` SHALL report the run's live state; `Steer` is specified below;
`Resume` SHALL keep the reference's parity. The package SHALL NOT import the
first engine's package at runtime. The engine SHALL pass the engine-contract
suite (`shards/engine/seams/contracttest`).

#### Scenario: The seam answers

- **WHEN** a goal run starts on `einohand` with a fake model that answers
  without a tool call
- **THEN** `Name` is `einohand`, the run streams a `session` event, its
  steps and a terminal `session` event, and `IsLive` is false afterwards

#### Scenario: Cancellation is idempotent

- **WHEN** `Cancel` is called twice on a live run
- **THEN** the run ends cancelled once, both calls succeed, and no event
  after the terminal one reaches the channel

#### Scenario: The run outlives the request that started it

- **WHEN** the caller's context is cancelled right after `RunGoal` returns
- **THEN** the run continues to its own end; only `Cancel` stops it

#### Scenario: A deadline is a failure, a cancel is not

- **WHEN** the run's deadline passes
- **THEN** the terminal frame says "goal deadline exceeded" and the
  execution ends `failed`

#### Scenario: The contract suite passes

- **WHEN** `contracttest.Suite` runs against the engine
- **THEN** every case passes, including streaming order, close-exactly-once
  and goroutine hygiene

### Requirement: The model is offered exactly one tool, `bash`

Every einohand run SHALL be offered exactly one tool definition: `bash`,
with `command` (a required non-blank string), `timeout_s` (an optional
integer) and `description` (a required one-line string of at most 160
characters), and no other properties — `additionalProperties: false` on
the wire and exactly those three keys, case-sensitive, on decode. No
builtin tool SHALL be offered under einohand. No middleware SHALL add a
model-facing schema. The tool's description SHALL name `karta help`, safe
examples and the ward requirement for shell commands. (Child runs arrive
with change 22; this change has root runs only.)

#### Scenario: One definition on every request

- **WHEN** a run's requests are inspected across the whole run
- **THEN** each request carries exactly one tool definition, named `bash`

#### Scenario: No builtin, no alias

- **WHEN** the engine's requests and inventory are inspected across a
  whole run
- **THEN** no definition or capability named `clock.now`, `echo`, or any
  `karta_`-prefixed name appears

### Requirement: A command whose first token is `karta` is mediated

The engine SHALL treat a command whose first token — after leading
whitespace, unquoted and unescaped — is the literal word `karta` as a
Karta command: parsed once into a verb and its arguments, never passed to a
shell. Once classified, a command that does not parse SHALL return a typed
`invalid_input` result and execute nothing. A command of any other shape
SHALL NOT be mediated; in this change it SHALL return a typed
`ward_required` result naming the follow-up (`karta ward use NAME`, which
arrives with change 20), and no process SHALL start.

#### Scenario: Mediated

- **WHEN** the model sends `karta memory recall "the auth decision"`
- **THEN** the command is parsed as the verb `memory recall` with its
  argument, and no shell is involved

#### Scenario: Invalid after `karta` refuses, never falls back

- **WHEN** the model sends `karta; date` or `karta memory recall`
- **THEN** the result is the typed `invalid_input` refusal and nothing runs

#### Scenario: Only the first token

- **WHEN** the model sends `ls | karta help`, `sudo karta help` or
  `$(karta help)`
- **THEN** the command is not mediated and returns the typed
  `ward_required` refusal

### Requirement: A verb executes under its inner name with policy parity

A mediated verb SHALL resolve to an inner capability name and execute
through the engine's tool seam with that name: PreToolUse hooks SHALL match
on it, the run's tool allowlist and the local-only rule SHALL apply to it,
the durable tool row and the `tool_call` event SHALL carry it, and
PostToolUse SHALL receive the inner tool's result (its output bounded to
4 KiB, whether it failed). Every hook decision — allow, warn or block —
SHALL be emitted as a `hook_decision` event; a hook runner's error SHALL be
a visible warn and SHALL refuse the call. A tool that reports failure SHALL
be recorded as failed. (Typed `Delegation` and `AfterApproval` results
arrive with change 22.) A verb for a capability the run is not offered
SHALL return the typed not-offered refusal and execute nothing. A denied
mutation SHALL NOT run.

#### Scenario: A hook blocks the verb

- **WHEN** a PreToolUse hook matcher is configured for an inner name and
  the model reaches that capability through a verb
- **THEN** the hook's decision is emitted under the inner name, and the
  refused verb does not run

#### Scenario: An allowlisted-out verb is refused

- **WHEN** a run whose allowlist excludes `memory_history` sends
  `karta memory history`
- **THEN** the result is the typed not-offered refusal naming the
  capability, and no hook sees it

#### Scenario: The record carries the inner name

- **WHEN** a verb completes
- **THEN** the durable tool row and the `tool_call` event carry the inner
  name, while the assistant row's tool call carries `bash`

### Requirement: Every step is durable before it is published

The engine SHALL append a tool-call intent before execution and the
result row after it — before the `tool_call` frame is published — and
SHALL persist every `agent_step`, `tool_call`, `hook_decision` and
`session` event before publishing it on the event bus, using only the
event kinds the contract already defines, with the run's session and
execution attribution. A durable write that fails SHALL NOT be silent: the
run SHALL end failed with the loss named. The run's terminal frame SHALL
be its last frame, and the run SHALL be unreachable (`IsLive` false,
`Steer` refused) before that frame is appended.

#### Scenario: Persisted first

- **WHEN** a tool call completes and the bus is inspected at publish time
- **THEN** the result row and the event row already exist in the store

#### Scenario: Refusals are events too

- **WHEN** a verb is refused by policy
- **THEN** a `tool_call` event with the refusal is persisted and published,
  attributed to the run

#### Scenario: A lost row fails the run

- **WHEN** an event append fails during a run
- **THEN** the run ends with the status `failed`, and a step names the
  loss before the run closes

### Requirement: Steering is queued, delivered at the next turn, or recorded undelivered

`Steer` SHALL queue user text for a live run and return its queue depth;
with no live run — including one that has ended — it SHALL return the
seam's `ErrNoLiveRun`. The queued submission SHALL be a store row and its
receipt before the frame is published. At the next turn boundary the
engine SHALL include the text as a user message and record the outcome
`dispatched`, then `confirmed` when the model answers; a submission never
delivered SHALL be recorded `undelivered` when the run ends.

#### Scenario: Queued, dispatched, confirmed

- **WHEN** the person steers a blocked run and the run's next turn happens
- **THEN** the store holds the queued row and its receipt, a `dispatched`
  and a `confirmed` outcome, and the model received the text as a user
  message

#### Scenario: Undelivered

- **WHEN** a run is cancelled with a queued steer
- **THEN** the outcome `undelivered` is recorded and published

#### Scenario: After the end

- **WHEN** `Steer` is called after the run's channel closed
- **THEN** it returns `ErrNoLiveRun`
