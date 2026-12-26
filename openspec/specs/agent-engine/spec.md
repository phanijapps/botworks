# agent-engine Specification

## Purpose

The base engine layer: goal runs as store-backed executions behind the domain.AgentEngine seam, a pluggable tool-provider foundation for research/skills/MCP, registry-driven agent definitions, and durable event streaming.

## Requirements

### Requirement: Goal runs execute as store-backed sessions

`RunGoal` SHALL create (or reuse) a session and a root execution in the local store, append the goal as the opening user message, drive the run to a terminal state (completed or failed), and record every step as durable timeline events plus transcript rows in that execution. A failed model or tool step SHALL fail the execution with its error recorded, leaving committed rows intact.

#### Scenario: A goal run completes

- **WHEN** a goal runs against a reachable model
- **THEN** the execution reaches completed, the transcript holds the goal and the assistant's steps, and replay yields the events in order

#### Scenario: A goal run fails mid-step

- **WHEN** the model or a tool fails irrecoverably
- **THEN** the execution reaches failed with the error recorded, and committed rows and events remain

### Requirement: The engine loop is bounded and tool-calling
The engine SHALL drive a tool-calling chat loop over the compaction-aware
history window for the run's execution scope, bounded by a maximum number of
steps per run. On the ADK path the loop SHALL be Eino's `ChatModelAgent`
ReAct loop under `adk.Runner` (final answer = a completion without tool
calls; the step bound = `MaxIterations`), with the engine's concerns
expressed as `ChatModelAgentMiddleware` implementations and tool wrappers.
Tools SHALL execute through the tool-provider seam only (adapted to the
framework's tool interface inside the engine adapter package); the engine
SHALL persist a tool-call intent before execution and a tool result row
after, emitting `tool_call` events. The loop terminates on a final assistant
answer, the step bound, or cancellation. ROOT runs MAY carry a pre-executed
intent analysis (prompt section + complexity-derived step budget replacing
the fixed bound); analysis absence, bypass, and failure are all valid run
states with no effect on the loop's semantics. The conformance suite SHALL
accept engines without analysis (the middleware is daemon-layer, not an
engine obligation).

#### Scenario: A run uses a tool
- **WHEN** the model requests a tool during a run
- **THEN** intent and result rows are persisted, a tool_call event is emitted, and the loop continues to a final answer
#### Scenario: The step bound stops runaway loops
- **WHEN** a run exceeds the maximum steps
- **THEN** it terminates with a recorded outcome rather than looping forever
#### Scenario: Budget override on analyzed runs
- **WHEN** a root run arrives with an analysis carrying complexity L
- **THEN** the loop's step bound is 16 for that run

### Requirement: Tools arrive through a provider seam

The engine SHALL consume tools exclusively via `ToolProvider` (enumerate tool definitions; execute by name with JSON args). This change registers exactly the builtin provider (`clock.now`, `echo`); skills, MCP servers, and subagent tools register additional providers later without engine changes. Unknown tool requests execute as typed error results the model can see.

#### Scenario: A second provider needs no engine change

- **WHEN** a future change registers another ToolProvider
- **THEN** its tools are offered and executed through the same seam

#### Scenario: Unknown tool

- **WHEN** the model names a tool no provider offers
- **THEN** a typed error result is recorded and returned to the model

### Requirement: Agent definitions come from the registry

A goal MAY name a registry agent (`~/.zbot/agents`); its system prompt, optional model override, and tool allowlist SHALL shape the run. With no agent named and none configured, a minimal wiring prompt is used. Model precedence: the request's model, else the agent's, else the run is refused with guidance to select one. No agent is hardcoded in code.

#### Scenario: A configured agent shapes its run

- **WHEN** a goal names an agent with a system prompt and tool allowlist
- **THEN** the run uses that prompt, that model if set, and only allowlisted tools

#### Scenario: No model resolvable

- **WHEN** neither request nor agent names a model
- **THEN** the run is refused with guidance to select a model

### Requirement: Runs are cancellable

`Cancel` SHALL stop a session's active run at the next safe point, mark the execution cancelled with committed rows intact, and cease event emission for it. Cancelling an idle session is a no-op success.

#### Scenario: Cancel mid-run

- **WHEN** a run is cancelled while awaiting the model
- **THEN** the execution records cancelled, no further events emit, and committed rows remain

### Requirement: Runs stream durable-first timeline events

Every run step SHALL emit timeline events (agent steps, tool calls, session lifecycle) for the run's session, in order, each ATTEMPTED durable-first: the durable row is written before the live notification, and a failed write does not suppress the live event (the engine's recorded posture, pinned by its characterization tests and owned by the follow-up backend-engine-run-ownership). Every event — durable row and live frame alike — SHALL carry the acting agent ("root" or the sub-agent's name) and the execution it belongs to, so a replayed timeline is as attributed as the live one.

#### Scenario: Event order matches execution

- **WHEN** a run completes with a tool round
- **THEN** durable replay yields the lifecycle, step, and tool events in execution order

#### Scenario: Rows are attributed on both paths

- **WHEN** a delegated child makes a tool call
- **THEN** the durable row and the live frame both name the child's agent and execution, and a replay after restart shows the same attribution

#### Scenario: Legacy rows are attributed through their execution

- **WHEN** the stream replays a row persisted before agents rode the payload
- **THEN** its agent comes from the execution it belongs to (root or the delegated agent)

### Requirement: Delegation executes as child runs

The engine SHALL offer a delegation tool to runs whose depth grant allows it, and executing it SHALL run the named agent as a CHILD run of the same session: its own execution record under the parent's, its own bounded step budget, its agent's inventory, delegation events in the parent's stream, and its final answer folded back as the tool result. Each delegation SHALL emit a started event (agent, task, execution) when the child begins and a completed event (agent, execution, token usage, duration, terminal status) when it ends, so a delegation is a first-class Timeline node. The conformance suite SHALL carry delegation cases (fold-back, unknown target, depth refusal, cancellation propagation) every implementation must pass.

#### Scenario: Conformance covers delegation

- **WHEN** the shared conformance suite runs against an engine
- **THEN** delegate-and-fold-back, unknown-agent, depth-refusal, and cancellation-propagation cases all hold

#### Scenario: A delegation has a lifecycle with its cost

- **WHEN** a child run completes
- **THEN** the parent's stream carries `delegation_started` before the child's steps and `delegation_completed` after them, the latter with the child's execution id, summed tokens, duration, and status

### Requirement: Research-run assistant rows persist reasoning

The engine SHALL persist the model's reasoning text (`reasoning_content` / `reasoning`) on every assistant row it writes, exactly as the chat path does, so the transcript carries what the model thought for each step.

#### Scenario: Reasoning survives a research run

- **WHEN** a root run's final step comes from a reasoning model
- **THEN** the final assistant row carries that step's reasoning text, and replay after restart returns it intact

### Requirement: Assistant rows persist per-step usage

The engine SHALL write each completion's prompt and completion token usage on the assistant row it produces, for root and delegated runs alike, so a run's cost is attributable per step — not only per execution.

#### Scenario: A run's cost is readable per step
- **WHEN** a root run completes three model steps
- **THEN** each assistant row carries that step's prompt and completion tokens, and their sum equals the execution's totals

### Requirement: Runs execute on the ADK spine behind the engine seam
The engine SHALL execute runs (root and delegated child) as
`adk.ChatModelAgent` runs under `adk.Runner`, consuming the runner's event
stream and translating it to durable-first `TimelineEvent`s (persist,
publish, stream — same posture and attribution as the legacy loop). Message
rows SHALL persist from middleware hooks (assistant rows after each model
call; tool rows from tool wrappers) under the run's execution record. Runs
SHALL remain revertible: the legacy hand-rolled loop SHALL stay selectable
by config for one soak cycle, and BOTH run paths SHALL pass the full
conformance suite.

#### Scenario: The engine seam is unchanged
- **WHEN** the run path switches between legacy and ADK
- **THEN** `domain.AgentEngine` (RunGoal/Resume/Cancel) behaves identically and the conformance suite is green on both paths
#### Scenario: Terminal states are described on the stream
- **WHEN** an ADK run fails, is cancelled, or hits the iteration bound
- **THEN** the failure/cancellation/step-bound is described as a streamed event before the channel closes and the execution row records the outcome

### Requirement: The first tool-free answer can be nudged once
A run whose agent declares `require_tool_use: true` that ends its FIRST
completion without tool calls SHALL receive one bounded nudge before the
answer is accepted: the answer row persists with empty tool calls, the
nudge rides a user message, and one continuation run (same execution
record) produces the accepted answer either way.

#### Scenario: The narrated research report is caught
- **WHEN** a `require_tool_use` child answers its task without any tool calls on its first completion
- **THEN** the answer is persisted with `ToolCalls "[]"`, one nudge runs, and the next answer is final
#### Scenario: A synthesis task is not penalized
- **WHEN** an agent without `require_tool_use` answers directly
- **THEN** the answer is accepted with no extra model call

### Requirement: The model context is budgeted
The engine SHALL bound what each model call re-sends. Tool results over the configured cap SHALL be truncated in the model-facing history to a head plus a pointer to the offloaded full content, retrievable by ranged read. Skills SHALL be offered progressively on the ADK path instead of injected as prompt bodies. Roots AND children SHALL receive in-run compaction when the composed request exceeds the compaction target, through the single reclaim pass defined below, visible as timeline events. Agents MAY declare a reasoning effort the engine passes to the model call.

#### Scenario: An oversized tool result is capped
- **WHEN** a tool returns content over the configured byte cap on the ADK path
- **THEN** the model-facing history keeps a head-and-tail preview plus a pointer, the original bytes are retrievable by a ranged read of the offload, the durable rows keep the original content, and loaded skill bodies are never capped
#### Scenario: A large newest delegation result is bounded before compaction
- **WHEN** a child returns a 423 KB result to its parent as the most recent tool exchange
- **THEN** the next model request carries the matched call and a preview capped at 12 KiB or the smaller configured cap, status, receipts, advisory if any, and a scoped reference, not the full body; the durable record remains complete
#### Scenario: Resume does not restore oversized raw results
- **WHEN** the same session resumes or restarts with oversized delegation history, including rows created before capping
- **THEN** replay on either supported loop keeps a bounded model-facing result with its matching call, and does not rerun the delegation to recover the body
#### Scenario: An interrupted tool exchange is not replayed
- **WHEN** an interruption leaves an assistant intent with only some of its tool results persisted
- **THEN** the next request omits that intent and its partial result set without changing the durable record or rerunning the tools
#### Scenario: Generic reduction sees a delegation from an agent no longer offered
- **WHEN** an older bounded delegation result is eligible by age for generic tool-result clearing but the tool is no longer on the live roster
- **THEN** generic clearing preserves its envelope, including the receipt list and ranged-read reference
#### Scenario: Skills load on demand
- **WHEN** an ADK run starts with progressive injection and an analysis that recommended provisioned skills
- **THEN** the run's prompt carries the skills' names (not the bodies), the skill tool offers exactly those, and a body enters context only when the model loads it; an agent declaring `tools: []` is offered neither the skill tool nor the offload reader
#### Scenario: In-run compaction is the kernel policy
- **WHEN** an ADK run's composed request exceeds the compaction target
- **THEN** the engine asks the `domain.Compactor` policy (never its own summarization logic), keeps the instruction and the structured recent tail verbatim, and emits a `compaction_triggered` event with before/after stats
#### Scenario: Children compact in-run
- **WHEN** a delegated child's composed request exceeds the compaction target
- **THEN** its history is reclaimed mid-run and the compaction is observable on the timeline
#### Scenario: Reasoning effort is per-agent
- **WHEN** an agent declares `reasoning_effort`
- **THEN** its model calls carry that effort (unset = the provider's default)

### Requirement: Tool calls pass through hooks
Every tool call, on either run path, SHALL raise PreToolUse before
execution — on the live plane, the dispatch alias and middleware-injected
tools alike — and PostToolUse after it with the output in the payload. A PreToolUse
block SHALL NOT execute the call: the model sees the hook's reason as a
recoverable tool error, recorded like a refusal. A PostToolUse block SHALL
replace the model-facing result with the reason while the durable row keeps
the real output. A warn SHALL proceed. The root run SHALL raise
SessionStart at its start and SessionEnd at every terminal with the status
in the payload; both are advisory (a block reads as warn).

#### Scenario: A blocked tool is never executed
- **WHEN** a PreToolUse hook blocks a call to a tool
- **THEN** the tool is not executed, the tool result the model sees is the hook's reason, and the `tool_call` row and event record the blocked text

#### Scenario: A post-hook hides the output from the model only
- **WHEN** a PostToolUse hook blocks after a tool ran
- **THEN** the model sees the hook's reason, the durable tool row keeps the real output, and the run continues

#### Scenario: The run's edges raise session hooks
- **WHEN** a root run starts and later reaches any terminal state
- **THEN** SessionStart fires at the start and SessionEnd fires once at the terminal with the status in its payload

### Requirement: Over-budget requests stop before dispatch
The engine SHALL preflight the final assembled model request against an estimated input budget for the selected model, accounting for output reserve and offered tool schemas. When it does not fit, the engine SHALL record an attributed budget failure without sending the request or rerunning tools. The compaction summarizer SHALL also preflight against its own model's budget.

#### Scenario: Late input pushes a compacted request over budget
- **WHEN** the message estimate fits but final tools or instructions push the assembled request over its estimated input budget
- **THEN** the provider is not called and the Timeline failure names the model, estimated size, and limit without logging request content

#### Scenario: The summary request is over budget
- **WHEN** a proposed compaction transcript plus its instructions exceeds the summarizer's own budget
- **THEN** the summarizer is not called, compaction does not report success, and the main request is still subject to its own preflight

#### Scenario: Provider rejects a request that passed the estimate
- **WHEN** a request passes preflight and the provider returns a generic HTTP 400
- **THEN** the provider failure remains distinct from a local budget failure and no tools or model call are automatically retried by this guard

### Requirement: One reclaim pass precedes the send guard

For each ADK parent and child call, once tool definitions and transient messages are assembled, the engine SHALL run at most one reclaim pass when the composed request exceeds the compaction target: approved previews first, then one bounded summary attempt only if needed. It SHALL NOT dispatch an oversized request or replay tools.

#### Scenario: Previews make enough room
- **WHEN** shortening older eligible replies brings the composed request within the compaction target
- **THEN** the engine continues the same run without calling the summarizer
#### Scenario: A summary is required and accepted
- **WHEN** previews are insufficient and the older span and summary both fit their budgets
- **THEN** the engine makes one summary attempt and adopts it only when complete and fitting
#### Scenario: The newest batch alone cannot fit
- **WHEN** the fixed payload plus the newest complete tool batch exceeds the local limit
- **THEN** the engine reports the typed overflow naming the protected content and retains saved work

### Requirement: A reclaim result is adopted only when complete and fitting

The engine SHALL adopt a reclaim result only when the summary completed within its output cap, the rebuilt request fits, and the original instructions, tool definitions, exact task, and newest complete tool batch are intact. Otherwise it SHALL leave the working history unchanged and retain saved work.

#### Scenario: The summary is cut off or does not fit
- **WHEN** the summary stops at its output cap, reports an unknown completion, or leaves the rebuilt request over the limit
- **THEN** the working history is left unchanged and no oversized request is sent

### Requirement: Agents can reread approved session messages by ID

The engine SHALL offer `get_message_by_id` to authorized runs. It SHALL return bounded excerpts of the approved model-visible message, with role, approved matching call or result ID when available, and a continuation offset. Access SHALL be checked on every read; an ID SHALL NOT grant access. The reader SHALL NOT replay tools or expose private reasoning, system instructions, denied content, or another execution's private history.

#### Scenario: Reopen paired tool history
- **WHEN** an agent requests an approved historical tool input or result by ID
- **THEN** the engine returns the approved excerpt and the authorized counterpart ID without repeating the tool
#### Scenario: Read a long historical message
- **WHEN** an approved message is longer than one page
- **THEN** the engine returns at most 4,096 UTF-8-safe bytes and an accurate next byte offset while approved content remains
#### Scenario: Guess a private ID
- **WHEN** an agent supplies a foreign, denied, unknown, or unapproved message ID
- **THEN** the engine returns no message content, counterpart IDs, or other private record metadata
#### Scenario: A parent reads a finished child
- **WHEN** a parent opens an approved handoff reference after the child finishes
- **THEN** it reads only the parent-visible handoff and cannot browse the child's private history
#### Scenario: The session is deleted
- **WHEN** a session is deleted while a read or a follow-up is in flight
- **THEN** the read fails without content and later lookups of its IDs return nothing

### Requirement: Compaction retains references to approved prior messages

Compaction SHALL label eligible history with stable approved IDs, use a separate editable `compaction.md` prompt, and verify retained references before use. Generated notes SHALL be carried as historical data, never as system instructions, and SHALL NOT alter policy, authorization, instructions, or mounted tools. The original system instructions, tool definitions, and exact task SHALL remain unchanged by compaction.

#### Scenario: Carry forward an unresolved source discrepancy
- **WHEN** approved older results contain different figures and compaction is required
- **THEN** the summarizer receives each result with its stable ID and is prompted to carry the figures, references, and unresolved comparison forward
#### Scenario: The summary invents an ID or contains an instruction
- **WHEN** summary output cites an ID absent from its approved input, or asks to alter policy
- **THEN** no readable link is created and engine policy, authorization, instructions, and mounted tools are unchanged
#### Scenario: Customize or remove the default prompt
- **WHEN** the operator edits or deletes `compaction.md`
- **THEN** the edit is preserved across restarts and the deletion is not undone by bootstrap

### Requirement: A summary's literals are checked before adoption

Every number, identifier, and post ID in a generated summary SHALL be matched against the approved compaction input before adoption, and unmatched items removed. Compaction input SHALL be the agent's own context only; a followed peer's posts SHALL be cited, never summarized as its own.

#### Scenario: A summary invents a number or post ID
- **WHEN** summary output contains a number, identifier, or post ID absent from its approved input
- **THEN** the unsupported item is removed before adoption and the rebuilt request is remeasured
#### Scenario: A followed peer's post is in view
- **WHEN** an agent compacts while it follows a peer whose posts it has read
- **THEN** the summary may cite those post IDs but the summarizer input excludes the peer's posts as material to condense

### Requirement: A follow-up turn keeps approved history within budget

An immediate follow-up in the same session SHALL hydrate only approved projections of prior history and SHALL remain within budget without repeating research. If it cannot, this SHALL be treated as a release-blocking defect, whether or not a durable cut marker is introduced.

#### Scenario: Follow-up after a compacted turn
- **WHEN** the user continues a session whose previous turn compacted
- **THEN** the next request carries approved history within budget and no completed tool is repeated

### Requirement: Slow model work remains cancellable without implicit timeout
Elapsed time alone SHALL NOT fail a model request. Karta SHALL report waiting and queue goal-preserving steering for a safe boundary; explicit cancellation, user-requested limits and genuine provider errors SHALL retain their meaning.

#### Scenario: Slow request
- **WHEN** a streaming or non-streaming request exceeds the observation threshold without an error
- **THEN** it remains in flight, waiting is visible, and queued steering is not represented as delivered or sent through a duplicate request

#### Scenario: Consumer disconnects
- **WHEN** a streaming consumer closes while the provider is silent
- **THEN** the provider stream is cancelled and resources are released without waiting for another chunk

### Requirement: Evidence review binds the actual goal and authorized sources
An independent review SHALL use reauthorized source evidence and the complete current intent, including accepted steering. Legacy evidence without adequate provenance SHALL be excluded; a verdict SHALL remain labeled unverified.

#### Scenario: Steering or source changes during review
- **WHEN** accepted steering or a source permission changes before the verdict commits
- **THEN** Karta revalidates the complete intent and sources or declines the verdict without duplicating inference

### Requirement: Local overflow is typed and terminal for the request

When the composed request exceeds the local input limit and the reclaim pass owned by `retain-session-history-through-compaction` cannot produce a usable request, the engine SHALL report a typed local overflow, retain prior work, and invoke no provider. The outcome SHALL NOT replay completed tools, retry a rejected provider request, or introduce a second recovery path.

#### Scenario: The complete request is 77 tokens over limit
- **WHEN** the tool schemas push an otherwise valid message set over the local input limit and the reclaim pass cannot produce a usable request
- **THEN** the engine records one typed overflow, retains saved work, and invokes no provider

#### Scenario: The protected content cannot fit
- **WHEN** the fixed payload or the newest complete tool batch alone exceeds the local limit, or policy denies reclaim
- **THEN** the engine reports the local overflow and retains prior work without invoking the provider

### Requirement: The user can retry synthesis without repeating research

An explicit synthesis-only retry SHALL use a bounded packet of approved evidence bound to the selected failed execution and preserve the original attempt. It SHALL NOT invoke delegates, research tools, or any history or delegation reader. If the evidence is missing, insufficient, or not approved, Karta SHALL identify the gap without treating unverified notes as established findings.

#### Scenario: A provider failure interrupts synthesis
- **WHEN** the user requests synthesis-only retry for a failed execution with durable source evidence that is currently authorized, fresh, reusable, and sufficient for a bounded packet
- **THEN** Karta records a new synthesis attempt and returns a report from the evidence without invoking any tool or delegate

#### Scenario: A follow-up or steer changes the research constraints
- **WHEN** synthesis recovery starts for a failed follow-up with earlier user instructions or steering
- **THEN** it supplies the original purpose and every retained root user instruction through the failed attempt exactly, alongside the latest goal

#### Scenario: Exact instructions and authorized evidence do not fit
- **WHEN** the exact recovery packet exceeds its safe reconstruction bound or the selected model's input budget
- **THEN** Karta stops before the provider call and asks for a larger context or narrower task instead of clipping the goal or an authorized source

#### Scenario: Saved results do not substantiate a claim
- **WHEN** the available results contain drafts without approved supporting evidence
- **THEN** the synthesis attempt identifies the missing evidence instead of awarding a verified verdict

#### Scenario: Saved evidence cannot be reauthorized or has expired
- **WHEN** saved evidence is stale, non-reusable, missing provenance, or its current permissions cannot be rechecked, including older MCP or delegated results
- **THEN** Karta excludes it, identifies an evidence gap, and does not replay research or send the excluded evidence to a model
