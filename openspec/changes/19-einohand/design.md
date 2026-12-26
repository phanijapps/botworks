# Design

The full plan is `plan.md` (v3 amendments in §0b); this file records what
change 19 decides. Facts below were read in the code at `main` `3621f86`.

## Context

- **Engines are their own units now.** `engines/eino` is the module
  `zbot/engine/eino`; the composition root publishes it on a
  `compose.Slot[domain.AgentEngine]` and asserts the concrete type once per
  recipe (`daemon/boot/mount.go` `getEngine`, `intentwiring.go`
  `intentRecipe`, `session_eviction.go` `recoveryRecipe`). Rule 6.6 measures
  every engine in `ENFORCED_ENGINES` (today `eino`) standalone, closure
  `zbot/zh`, `zbot/shard/*`, itself. Rule 5.1 admits Eino under `engines/`.
- **The seam** is six methods (`zh/domain/engine.go:11–36`): `Name`,
  `RunGoal`, `Resume`, `Cancel`, `IsLive`, `Steer`. The intent wrapper, the
  daemon's handlers, the scheduler and the contract suite consume it.
- **The engine-contract suite exists**: `contracttest.Suite(t, fx)` and
  `CheckFoldBack` (`shards/engine/seams/contracttest`) pin the streaming and
  fold-back contract; the first engine runs it
  (`engines/eino/adapter_test.go:273`).
- **The first engine's execution path is name-keyed** (`engines/eino/hooks.go:111–240`:
  hooks match on `HookEvent.ToolName`, refusals switch on the name, typed
  results ride `domain.Result`, `zh/domain/tool.go:48–49`). A one-tool engine
  that wrapped tools as strings would silently lose every policy — so its
  seam must carry the inner name (plan.md §4, amendment 9).
- **FreeHand's tool**: `command` required, `timeout_s` optional, and
  `description` required by `tool_specs()`
  (`FreeHand/src/freehand/runtime/agent.py:273–296`).

## Goals / Non-Goals

**Goals.**

1. A second engine module that implements the seam and passes the
   engine-contract suite.
2. Exactly one model-facing schema, `bash`, root and child.
3. A command whose first token is `karta`, parsed once and executed on
   einohand's seam under the inner name, with policy parity.
4. Durable-first rows and events in the contract's existing kinds.
5. The module measured by the existing rules — no new rule, no amendment.

**Non-Goals (this change).** Selectability (23); any shell execution (20);
skill discovery (20); the context view (21); delegation threads and feeds
(22); prompt composition (out of scope for the sequence); the first engine's
ADK middleware stack; any contract change.

## Decisions

### D1. Its own module under `engines/`, measured like the first

`engines/einohand` → `module zbot/engine/einohand`, `replace` to `../../zh`
and `../../shards/engine` (the shards it reads: store, registry, providers,
hooks, compaction); listed in `go.work`; `ENFORCED_ENGINES="eino einohand"`;
its own `boundary_test.go` (the first engine's pattern). No runtime import
of `zbot/engine/eino`.

*Alternative:* inside `shards/engine`. *Rejected:* an engine is not a
capability (18). *Alternative:* a profile of the first engine. *Rejected:*
the owner chose a separate engine; a profile carries the first engine's
complexity and edits its shared path.

### D2. A lean driver on Eino, not the ADK middleware stack

Explicit code over Eino's model and message types: compose the request, call
the model (streaming), parse the one tool's calls, execute on the seam,
append, repeat; bounded by a step limit and cancellation. The first engine's
ADK path earns its keep by composing middlewares for a per-tool surface;
einohand has five concerns that are clearer as straight-line code
(plan.md §2: ~3.4k lines of engine against the reference's 11.8k).

### D3. One `bash` schema, FreeHand's exactly

`command` (required, non-blank), `timeout_s` (optional integer),
`description` (required, one line, ≤ 160 characters), `additionalProperties:
false`. The description advertises `karta help`, safe examples and the ward
requirement. No builtins; no middleware schema; no aliases as extra schemas.

### D4. `karta` at token 0, and only there

Leading whitespace trimmed; an unquoted, unescaped literal first word
`karta` (ending at whitespace, end of input, or a shell control delimiter)
is mediated. Once classified, invalid syntax is a typed refusal — never a
fallback to the shell. `karta; date` refuses; `ls | karta …`, `sudo karta`,
`$(karta …)`, `env`/`nohup`/`exec karta`, backticks, a quoted or escaped
`karta`, and `kartax` are shell territory, stated in the tool description.
In 19 the shell path answers a typed `ward_required` result naming the
follow-up (`karta ward use NAME`, which 20 brings); 20 routes it to the
ward shell's bounds.

### D5. Inner names on einohand's own seam

The parser resolves the verb to an inner capability name; the engine's seam
executes it with THAT name: hooks match it, the allowlist, local-only and
depth rules apply to it, the durable tool row and the `tool_call` event carry
it, PostToolUse receives the typed `domain.Result` unchanged. A verb for a
capability the run lacks is the typed not-offered refusal. Stable result
codes: `invalid_input`, `not_available`, `denied`, `ward_required`,
`timeout`, `cancelled`, `exit_nonzero`, `tool_failed`; errors never echo raw
arguments.

### D6. Durable-first, in the contract's kinds

Intent rows before execution, the result row after it and BEFORE its
`tool_call` frame, every event appended before publication (rule 4), in the
existing kinds only. The wire name (`bash`) stays on the assistant row's
`tool_calls`; the inner name on the tool row. A failed durable write is
never silent: it is counted, named in a step, and fails the run. The exit
sequence is fixed: the run becomes unreachable (`IsLive`, `Steer`),
undelivered steering is recorded, losses are applied, the session-end
hook's decisions precede the terminal frame, the execution row closes, the
terminal frame is LAST, the channel closes once; the exit's own
context starts at the exit, never at run start (a run longer than that
budget still writes its last rows). The run's context is
detached from the caller's request (the daemon's handler returns at once);
the request's deadline, else the goal timeout, bounds it; a deadline is a
failure ("goal deadline exceeded"), a cancel is not.

### D6a. Hooks, steering, and the first engine's shapes

Every hook decision is emitted (allow, warn, block); a runner error is a
visible warn and refuses the call; the post-tool hook reads 4 KiB of the
result and its own words are sanitised in the frame. Steering follows the
first engine exactly against the real store: the submission id is the
queued event's id, the store writes the row and receipt, then the queue,
then the bus; outcomes carry no payload text and go to the bus, not the
run channel.

### D7. The contract suite is the gate

`contracttest.Suite` runs against einohand with the fixture shape the first
engine uses: streaming order, durable-first publication, cancellation, the
fold-back. This is what "same protocol" means mechanically.

### D8. What 19 refuses on purpose

No shell runs (20), no skill verb beyond the parser's grammar (20), no view
(21), no child threads (22). Each has its typed result so the model is told
the truth, never handed a silent no-op.

### D9. Nothing is selectable yet

The build-time switch (`-tags einohand`, the per-engine wiring file, the
Taskfile targets) is change 23. Until then the product contains `eino` only,
and `config.yaml`'s `engine`/`engine_loop` keys mean what they mean today.

## Risks / Trade-offs

1. **A name-keyed check missed by the new seam** — S1's zero-tolerance list
   and D7.
2. **The loop's own correctness** — the contract suite plus the fake-model
   round in `TestEinohandEngineSeam`.
3. **The stale persona** names tools that are verbs now — accepted for the
   sequence by the owner; the tool description carries the mapping; S2 in 23
   measures it.

## The first spike, and the numbers that kill it

**S1 — the seam, without a provider (inside 19).**

- **K1 (zero tolerated):** a wrong inner identity on a row or an event; a
  denied mutation that ran; a lost typed approval; an orphan row; a live and
  a replayed frame that disagree; a second schema on any root or child
  attempt. Any hit stops 19 until corrected — no alias schema as a workaround.
- **K2:** the driver needs a second model-facing schema (a provider forcing
  one per inner tool). Hit → "one schema" is killed; stop and re-plan with
  the owner.

## Migration Plan

Nothing migrates: no config, no store migration, no contract change; the
first engine and its tests are untouched.

## Open Questions

None — every question the plan raised is decided (`plan.md` §0, §12).
