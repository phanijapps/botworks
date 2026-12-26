# engine/einohand

Karta's engine — behind the one protocol (the eino engine was retired in 30)
(`zh/domain.AgentEngine`), with different inner workings. It lives under
`engines/` (18), its own module `zbot/engine/einohand`; its closure is
`zbot/zh`, `zbot/shard/*` and itself (`boundary_test.go`, gates rule 6.6);
it never imports another engine (none exists — the eino engine was
retired in 30). The one engine: `daemon/boot/engine_einohand.go` mounts
it; the product (`task build:agent-jk`) carries it.

## Package organization (inside `engines/einohand/`)

All engine capabilities are cleanly organized as focused subpackages inside
this module (zero circular deps, every subpackage tested independently):
- `bashtool/` — FreeHand `bash` JSON schema, strict validation, refusal codes.
- `skills/` — FreeHand skill capabilities (`karta skill list`, `karta skill search`).
- `mcp/` — MCP discovery and invocation (`karta mcp list`, `tools`, `describe`, `call`) + agent MCP server filtering.
- `compaction/` — Context clearing & input-guard bridge over `shards/engine/compaction` + per-agent policy overrides.
- `delegation/` — Subagent delegation verbs (`karta delegate run|wait|status|cancel|read`) and tool wrappers.
- `agents/` — Declarative agent definitions, `$<agent> <prompt>` command parser/resolver, and `karta agent list|show` plugin verbs.
- `lib/` — Eino-free shared engine runtime libraries (`store`, `registry`, `registrypiece`, `config`, `providers`, `modelsdev`, `modelrouting`, `sysprompt`, `hooks`, `compaction`, `resourceindex`, `noclobber`, `seams`, `wardtest`, `memtest`), boundary-guarded so consumers never pull in Eino.
- Root `einohand` — Unified `Engine` (`RunGoal` with integrated `RootPrep` replacing retired `intent`/`intentpiece`, `Cancel`, `IsLive`, `Steer`, `ExtendSteps`, `NewCommandTool`), driver loop, budget/meter, bridge, steering, and durable-first records.

## What it is

- **One model-facing tool, `bash`** (`bashtool/schema.go`): FreeHand's schema
  exactly — `command`, optional `timeout_s`, required `description`. No
  builtins (`clock.now`, `echo` are never offered; the model runs `date`).
- **`karta` at the first token only** (`karta_command.go`): a command whose
  literal first word is `karta` is parsed once (POSIX-style quoting, `--json`
  captured verbatim, `--` for a literal task) and executed on this engine's
  own seam; a pipe, `sudo`, `$(…)`, `env`, `nohup`, `exec`, backticks or a
  quoted `karta` is a shell command and never reaches the verbs. Invalid
  after `karta` is a typed refusal, never a fall-through.
- **Result rendering** (`capability_result.go`): a typed refusal's code, the
  error text, what the person sees of a post-tool decision and the bounded
  echo of model-authored text — pure functions the dispatch reads.
- **Inner names on the seam** (`capability_dispatch.go`): a verb resolves to
  an inner capability name (`memory recall` → `memory_recall`) and executes
  with THAT name — PreToolUse/PostToolUse hooks match it, the agent
  allowlist, the local-only rule (no shared-memory writes) and the builtins
  filter gate it, the durable tool row and the `tool_call` event carry it,
  while the assistant row's tool call keeps the wire name `bash`. Refusals
  are typed codes the model can read: `invalid_input`, `not_available`
  (not a command, or one this build does not offer — never a change
  number), `not_offered`, `denied`. (`ward_required` is retired: 20 made
  the shell the default path.)
- **A plain command is a script, 64 KiB** (`bashtool/schema.go`
  `MaxScriptBytes`, 28): a script can exceed the 16 KiB limit on a mediated
  command line. A `karta …` command keeps that bound (`karta_command.go`).
- **The shell is the default** (`goal_driver.go` `resolveBash`, 20): a
  command whose first token is not `karta` is the `shell` capability's
  call — dispatched like any verb under that inner name, in the run's
  working directory (the active ward's, else the session's run directory
  under `~/.zbot/runs/`). A product without `shell` refuses `not_offered`.
- **Managed jobs** (`managed_jobs.go`) wrap an offered shell in a root
  run. `karta job run` is direct-only. The engine owns the receipt, checks
  current authority and waits for the product's joined process outcome.
  The script bridge and delegated runs cannot start managed work.
- **`karta` from scripts** (`bridge.go`, 20): on the first `shell` call the
  engine opens `<rundir>/karta.sock` (a short temp home when the path
  would be too long) and puts it on the call's context
  (`zh/domain.RunBridge`); the product's shell tool writes a `karta` shim
  first on `PATH` that dials it in the binary's `__karta` mode. Every call
  takes the ONE dispatch path under the run's scope, is recorded as a
  `script:<n>` row and a frame nested under the shell step (its
  `ParentID`), and never replays to the model (`historyMessages` skips those
  rows). Exit codes: 0 result, 1 the tool failed, 3 a refusal, 4 the run
  ended (the bridge closes before the terminal frame).
  Explicit `karta ui publish --json` in an outer research shell command
  grants publication for that originating step only. The inner candidate
  waits for the outer post-tool approval, then commits to the run's staged
  surface. The outer command/output are projected to a short receipt.
  The literal scanner ignores quoted examples and conservatively treats
  unquoted mentions as publication intent to protect draft history.
- **Ward and MCP verbs** (20): `karta ward list` → the ward index `wards`,
  `karta ward ls PATH` → `ward_list`, `karta ward use/create` →
  `ward_use`/`ward_create`, `karta ward read/write PATH` → `read`/`write`
  (the product's names; `ward write PATH --json {…}` merges the path);
  `karta mcp call SERVER TOOL --json {…}` → the typed `mcp_<server>_<tool>`
  when offered, `karta mcp tools SERVER` lists them. `ward_use` and
  `ward_create` carry the local-only policy through
  `modelrouting.NewWardGuard` against `Deps.WardHost` — a run that did not
  start local-only may not enter a local-only ward (the first engine's and
  the chat plane's rule, inside the hooks around the tool).
- **Discovery carries the arguments** (`help.go`): `karta help` lists every
  verb the run may use with a one-line summary; `karta help VERB` and
  `karta VERB --help` answer with the capability's description, its schema
  (`Def().ParamsJSON`, rendered) and an example derived from it — all from
  the live inventory, nothing executed and no hook run. `--help` alone is recognised before
  a verb's arguments are validated, so asking is never a parse error; a
  family (`karta help memory`) lists its verbs; a later, unoffered or
  unknown verb answers typed. Every parse-time refusal about arguments
  names `karta help VERB`. `karta --help` and `karta help --help` are
  `karta help`; a family alone names its list; a blank verb and a
  no-argument verb given words are `invalid_input`, never a panic. (26:
  the owner's session spent 9 of 12 requests discovering a schema the
  engine held.)
- **The lean driver** (`goal_driver.go`, `goal_engine.go`): over Eino's
  model and message types, not the first engine's ADK middleware stack —
  steering → request → model → rows → the tool's calls on the seam →
  repeat; bounded by steps, model calls, the deadline and cancellation.
  The run outlives the request that started it (the daemon's handler
  returns at once; `Cancel` is the seam). The exit sequence is fixed: the
  run becomes unreachable, undelivered steering is recorded, a lost
  durable write fails the run, the session-end hook's decisions precede
  the terminal frame, the execution row closes, the terminal frame is
  LAST, the channel closes once.
- **Hooks** (`capability_dispatch.go`): every decision is emitted (allow,
  warn, block); a runner error is a visible warn and refuses the call; the
  post-tool hook reads 4 KiB of the result, and its own words are
  sanitised in the frame — the first engine's shapes.
- **Steering** (`steering.go`): the first engine's shapes against the REAL
  Explicit composer updates use `SteerRun`, which fences admission to the verified attempt ID under the run lock. Legacy session-only callers retain `Steer`.
  store — the submission id is the queued event's id; the store writes the
  row and its receipt; then the queue; then the bus. Outcomes (dispatched /
  confirmed / undelivered) carry no payload text (the store refuses one)
  and go to the bus, not the run channel.
- **Durable-first** (`run_records.go`, constitution rule 4): every event
  is appended to the store, then published on the bus, then streamed; the
  rows are the store's own shapes so the Timeline Tree and the UI read
  einohand runs like any other's.

## Boundaries

- Imports: the kernel, the capability shards (store, providers, registry,
  hooks, compaction's request guard), Eino. Never another engine (none exists since 30), never
  the daemon, never the product.
- The protocol is the obligation: `TestEinohandContractSuite` runs the
  engine-contract suite every engine must pass (`shards/engine/seams/
  contracttest`). Inner workings may differ from the first engine by
  design — what the first engine proves by machinery (exact-evidence
  replay, handoff admission, receipts) is not here; see `plan.md` §1.

## Entry points

- `New(Deps) *Engine` — `Deps`: the provider store, the store, the bus, the
  capability provider, the agent roster snapshot, the hook runner, the
  input budget, the default step bound and prompt, and the model builder
  (tests inject a fake).
- `RunGoal` / `Cancel` / `IsLive` / `Steer` / `Resume` (declared not yet).

## Run records keep the model's thinking

Every assistant row the run persists (`appendAssistant`, and the staged
answer a result card attaches to) carries the reply's `ReasoningContent`
on `store.Message.Reasoning`. The column was always there and Quick Chat
always filled it; the engine dropped it at this seam, so a 3,000-token
first step left no trace of what it weighed and "why was that step slow"
had no answer once it was over. The transcript serves it (`ChatMessage.
reasoning`) and the session view shows it as a collapsed Thinking block.
The wire replay never includes it.

**Where earlier thinking goes back** (`lib/providers/reasoning_back.go` —
Freehand's list, borrowed): only to a model whose maker expects it
(`SendsReasoningBack` — DeepSeek, Moonshot/Kimi, Z.ai/GLM, MiniMax, Qwen,
OpenRouter; by model name first, then by endpoint), because generic
OpenAI-compatible servers often reject the field. Within a live run the
reply objects carry it and the Eino chat model serialises
`reasoning_content` (`TestLiveLoopSendsReasoningBack` pins the request;
`TestSurfaceHistoryKeepsReasoning` the one copy our code makes). Across a
user turn and on a resume, `historyMessages` rebuilds it from the rows for
those makers and leaves it out for the rest — and says so on the timeline
("earlier reasoning not carried over — … does not take it back"), as
Freehand notes it. Not borrowed: Freehand's filling of `reasoning_content:
""` on a tool-call reply with none (DeepSeek and Kimi reject a MISSING
field) — Eino omits an empty field; it would take a request-level hook.

**How much of a step was thinking**: `messages.reasoning_tokens` (the
usage's `completion_tokens_details.reasoning_tokens`; absent when the
provider does not report it) is on the transcript as
`ChatMessage.reasoning_tokens`, and the session view's Thinking block reads
"Thinking · 1.2k tokens". `TestReasoningTokensAreKept`.
`TestSecondTurnCarriesReasoningForwardOrSaysIt` pins the gate both ways.

## Tests (each named in the change's ACCEPTANCE)

`go test -race ./...` from this directory (GOWORK=off, CGO_ENABLED=1):
`TestEinohandEngineSeam`, `TestEinohandDurableEvents`,
`TestEinohandCommandRouting`, `TestEinohandInnerPolicy`,
`TestEinohandSteering`, `TestEinohandContractSuite`, `TestBoundary`. Every guard was
plant-falsified (tasks.md of change 19). 20 added `TestPlainCommandRuns`,
`TestPlainCommandWithoutTheCapability`, `TestKartaCallableFromScripts`,
`TestScriptCallsAreRecordedNotReplayed`, `TestWardVerbs`, `TestMCPVerbs`,
`TestRefusalsNameThePresent`, `TestBashDescriptionLeadsWithTheShell`,
`TestHelpReachesTheWardAndMCPVerbs`, `TestParallelScriptCallsGetDistinctIds`,
`TestNoBridgeForAPlane`, `TestInFlightKartaCallWhenTheRunEnds`,
`TestKartaWithNoWordsIsRefused`, `TestWardEnterGuardedByLocalOnlyPolicy`
(`shell_test.go`; the script stand-ins need `python3` on PATH — the
suite fails outright without it); 26 added the help tests (`help_test.go`).

## The command surface as a tool (24)

`NewCommandTools(CommandToolOptions)` returns the detected shell facades
(`bash` and/or `powershell`) over one shared capability dispatcher; `Exec`
runs the engine's own parse → dispatch path against the plane's
capability provider — hooks match the inner name — and sets
`Result.ExecutedAs` so the mounting plane records what ran. A plain
command runs as `shell` in the plane's working directory (the run scope
rides the call's context; a chat exchange has no bridge, so `karta` is not
reachable from a script there — its description says so). The chat
exchange mounts it (Quick Chat offers the detected shell tools).

## The meter (32)

After every step of a goal run the next request ends with one
request-only line on its last message (`goal_driver.go`: `metered`,
`meterLine`): `[step k of N · context ≈ T tokens · O out so far · E]` —
the step just finished out of the budget, the context estimate of the
request about to be sent (messages, tool definitions and the framing reserve, measured after reduction), the
completion tokens so far, the elapsed time. The first request carries
none; nothing is stored or emitted. Quick Chat's rounds are the chat
plane's and have none; 33's checkpoint will be told through this line
(not built yet).

## The budget is the model's to decide (33)

`budget.go`. At the step bound — under `budgetCeiling` (96) — the loop
makes one tool-free request (`checkpoint`: the request plus the meter and
`checkpointInstruction`) asking for one JSON decision; a well-formed
continue grants `min(N, ceiling − bound)` steps (≤ 16 asked) and the loop
goes on without spending a step; anything else ends the run through
`finishNow`, a tool-free request whose reply is the final answer — a run
never stops at the bound without the model's words. At the ceiling the
model is not asked. `ExtendSteps` is the Continue endpoint's seam
(`domain.StepExtender`, forwarded by the intent wrapper): a grant joins
`liveRun.grants` and is drained before the bound is judged. Every
decision is an `agent_step` text on the Timeline. `driveInput.chatFree`
is the same model with no tool bound.

## `karta skill list` (34)

`skilllist.go`: an engine-owned tool (`skill_list`) in every run's inventory when the composition root supplies `Deps.SkillsForSession` — the session's skill rows (name, description, path), or "No skills are indexed for this run." The model reads a skill with the shell; `karta skill search` is 35's.

## `karta skill search` (35)

`skillsearch.go`: `skill_search`, beside `skill_list` in every run's inventory when the root supplies the session's skills — `registry.Search` over the session's rows — the top eight as plain rows (a longer result ends with the count of the rest, naming `karta skill list`; a miss names it too). `karta help skill` lists both verbs.

**MCP in the first prompt (36).** Nothing in the engine moved: `karta mcp tools SERVER` and `karta mcp call SERVER TOOL --json {…}` are as they were. The research kind's `<mcp>` section now lists the configured servers before the first step, so the model no longer has to guess them from `karta help`.

**The context policy before every send (37).** `Engine.checkRequest(provider, modelID, limit, msgs, tools)` asks `contextPolicyFor` — `Deps.ContextPolicyFor` (the root's mapping), else the standard policy `compaction.One` — and is the only place a request is refused before the provider; the main loop, the checkpoint and the finish request call it. The refusal text and its `agent_step` are unchanged; a nil `ContextPolicyFor` is `compaction.One` — the guard and the clearing.

**Delegation, the verb (40a).** `delegation.go` (the delegator) + `delegation_tools.go` (the five capabilities) + `delegation_verbs.go` (their words) + `delegation_child.go`: `karta delegate run --agent NAME -- TASK` starts a CHILD — a separate execution in the parent's session (`store.StartChildExecution`: `parent_id` = the root's execution, the agent, the task), on the same `drive` loop with its own context (its agent's body + `childFooter`, the task; never the parent's rows — `history` keeps the run's execution's rows only), 8 steps and 20 calls, no checkpoint, the parent's resolved model, its agent's `tools` allowlist, never a delegate verb. The verbs are capabilities on the seam (`delegateVerbs` → `runInner` under `delegate_run`/`_wait`/`_status`/`_cancel`: hooks, the root agent's `tools` allowlist, rows), offered only to a root with a delegator (`delegatorFor`: `Deps.Delegation.MaxDepth` above 0, a roster, a store); a root offered `delegate_run` carries `delegationNote` in its prompt and `karta help delegate` lists the agents. The child's context is its parent run's (`WithoutCancel` + `AfterFunc`), never the bash call's; a launch reserves its slot under the lock before its row is written (two bridged launches cannot both pass the cap; a launch the run's end overtakes is closed, never orphaned); `launch`/`supervise` forward its frames to the parent's channel through `forward` — never after `closeStream`, which the parent's exit calls before its channel closes — and record `delegation_completed` on a quiet scope (record and bus first); the parent's exit `join`s its children on a budget of its own before the terminal frame, and a straggler is dropped from the stream, not from the record; `wait` is bounded by `--timeout` and the call and never cancels; the children cap answers `busy`; a child opens no session and closes none (no session event, no session hooks); the stream closes right after the join, so the terminal frame is LAST. The bash call's id rides the context (`withCallID`) onto the started event. `karta delegate read ID [--offset BYTES]` (40b) pages a child's answer at 4 KiB on a rune boundary under a header naming the bytes and the next page — for any child of the session with a recorded answer (`store.ChildExecution`), while `wait`/`status`/`cancel` stay bound to the run that started the child; `wait` returns the first 8 KiB of a long answer and says where to read on (`answerHead`). A capability's own typed refusal (`[code] text`, as the delegation verbs answer) keeps its code on the seam (`typedRefusalCode` in `execInner`): a script's bridged call reads the bridge's refusal exit (3), never the failure exit (1).

**Junk is cleared before the guard (39).** The standard working target is 32,768 input tokens. Prior read shell and file bodies can be excerpted, and only authorized live shell references are carried. `clearing.go`: `clearContext` maps each composed request to sizes, asks the policy (`compaction.Cleaner`), stubs the planned tool results and emits `compaction_triggered` with the stats — at all three send sites (the loop, the checkpoint, the final answer), before `checkRequest`; the meter line reflects the cleared size. Request-only: the stored rows keep their text.
