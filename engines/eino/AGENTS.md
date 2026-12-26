# engine/eino

The CloudWeGo Eino adapter — the first engine, under `engines/eino` (18;
module `zbot/engine/eino`). Only engines import Eino (go-rules 6.6); this
module's closure is `zbot/zh`, the capability shards and itself — never the
daemon, a product, or another engine (`boundary_test.go` enforces it). The
composition root publishes the adapter on the plate's `domain.AgentEngine`
slot through `piece/` (`engines/eino/piece`), the one caller of `New`;
no shard names this package. A bounded loop over
Generate + WithTools with direct control of step counting, cancellation
checks, and durable-first event emission.

Delegation results must have a body boundary matching the entire original
write-up and valid UTF-8 on both sides of that boundary. Invalid results are
refused before hooks or model delivery, and staged actions are not run.
Approved child write-ups are stored separately from compact Timeline receipts.
For completed root rounds with host-audited sources and no matching trusted
result hook, the model request includes the full write-up and approved source
views after budget and source-policy admission. Selection is durable and is
reauthorized on replay. Audited nested write-ups and their approved source
views are included when their whole proof chain can be rechecked. Generic
source provenance, matching hooks and incomplete candidates still need full
delivery support. New root and
nested handoff identities and
their parent chains are tracked in the run's history policy and rechecked
under the model-admission lease. Present exact root receipts are restored on
replay. A marker identifies new handoffs even if their exact row is deleted,
but absence of both marker and row does not prove a receipt is legacy.
Full handoff admission binds the originally dispatched delegation tool name.
Older exact handoffs without that independent identity fail closed on replay.
New handoffs also attempt to save a bounded candidate source manifest. A
missing candidate for a saved exact handoff stops the parent. The candidate
does not itself prove source completeness or authorize replay.
Goal-run tool-call intents bind to the issuing attempt before either execution
loop invokes tools; a failed intent write stops the tool round. Older or
non-goal paths without an attempt remain unbound and cannot establish audit
completeness.

- `Adapter` implements `domain.AgentEngine` (RunGoal/Cancel; Resume is
  declared not-yet — the contract suite pins that deferral).
- Root history reads validate the persisted current-goal sequence. A prior
  MCP or delegation result without trusted provenance stops continuation
  before a model call, since later assistant text may repeat that result.
  Root MCP results saved with a process identity and exact-view tombstone can
  continue while that same capability and source-agent policy remain valid;
  guarded child MCP sources can also continue while every source and possible
  recipient chain is currently authorized. Legacy unmarked children, missing
  or denied MCP occurrences, and mixed historical feed/MCP child histories
  stop conservatively. Process replacement or restart invalidates MCP reuse.
  `history_policy.go` conservatively refuses historical tool content when a
  current tool hook would inspect it or the named root agent no longer permits
  the tool, rechecking before each model call under
  the daemon's short registry admission lease, including local fallback and
  restricted-model dispatch. Already admitted calls may complete after a
  policy edit. This is a negative check, not proof of current authorization;
  broader historical reauthorization remains open. Until delegation-result
  lineage can prove a narrower dependency, a child at the host depth cap is
  conservatively blocked from receiving tasks derived from prior delegations,
  even when a historical receipt could otherwise be read.
  Historical feed pages and pages read during the current run are rechecked at
  each request against the exact page and the real reader chain. Dependencies
  carried through child handoffs still need durable lineage across restart.
  Guarded child feed occurrences are restored and reauthorized across
  continuations; an unmarked child with prior root output stops because its
  feed reads cannot be proven complete. Source unions may over-block siblings.
  A matching current feed hook conservatively blocks later reuse even when it
  approved the original read; per-occurrence hook proof remains open. Source
  ancestors must retain feed access even where a private page may never have
  passed through every ancestor; per-hop lineage could narrow this.
  Restored ward-read receipts are checked with their current ward identity,
  source actors and conservative potential recipients at model admission.
  Successful live reads mint receipts after hook approval while the original
  ward incarnation and epoch are checked through commit. Retained prior reads
  without receipts stop continuation. Failed concrete ward reads and
  hook-denied reads record fixed non-source results so they can be continued;
  custom and older reads without proof remain blocked. This does not complete
  recipient or generic-tool authorization.
- Host-dispatched root `echo` and `clock.now` occurrences get versioned
  receipts bound to their saved call and approved view; names or tool-supplied
  claims cannot mint those receipts. Prior unreceipted builtin-looking results
  stop before model dispatch, and current builtin availability, root/recipient
  policy and guarded child coverage are checked under admission. These receipts
  do not prove that text echoed from another source is authorized; generic and
  other generic tool dependency completeness remains open. New delegated
  builtin calls use separate audited receipts, source ancestry and conservative
  same/later-attempt recipient checks; old unmarked children and missing
  receipts stop continuation. Root and child pre/post-hook denials record a fixed
  refusal so a proven denial can continue without replaying the call; failed
  non-hook results still require provenance.
- Post-tool hooks receive a 4096-byte preview. A larger result is refused
  before model reuse if any post-tool hook ran, or if the runner cannot prove
  none matched; a fixed hook decision explains the review limit. This avoids
  treating a prefix review as approval of unseen bytes. A future full-review
  protocol must handle hook failure and staged-action results explicitly.
- Native fetch reuse metadata and source-cache approval require dispatch to
  the run-owned `Retrieval` instance, not merely the tool name or a result's
  claim. Root fetches atomically record their attempt, named-agent bit, exact
  view and persisted-call arguments. Newly guarded child fetches record their
  source execution and root attempt as well. Live and historical native source
  dependencies are rechecked under the source lease with their actor and
  potential recipient chains. Reusable historical content and its possible
  derivatives are labelled unverified, including in the final answer; fresh
  evidence and synthesis recovery retain the short freshness limit. Unknown
  old results stop continuation, while a fixed, host-recorded refusal permits
  a denied fetch to be retried. Ward-bound sources carry a process-local pinned
  ward identity and policy snapshot; leaving a ward or restarting the daemon
  invalidates that identity until a reauthorization flow is available.
- `newModel` is the unexported model-factory seam: tests inject fake
  generators (no live provider); production builds the OpenAI-compatible
  client. The models cache keys on provider/model/token-hash.
- Known, pinned bugs (characterization tests in adapter_test.go flip
  when the run-ownership follow-up lands): caller ctx is detached after
  RunGoal returns (F-23); same-session overlap orphans the first run's
  cancel handle (F-24). The model cache includes the resolved BaseURL so
  provider endpoint edits cannot reuse a client bound to an older URL.
- Imports engine + domain + providers + store + tools + eventbus;
  nothing else may import eino.

- `Adapter.DropWard(sessionID)` resets the session's ward host on
  leave-ward so the next run starts unhosted (wired via the server's
  `SetWardDropper`). Tool-call bus events carry `Text` = tool name
  (every SSE consumer renders it).

- Ward events (add-ward-hosting): the per-session host's transition
  observer → `emitWardEvent` persists `ward_entered`/`ward_created`
  with the `WardEventPayload` then publishes (the F-15 posture).
  `delegateTool` composes the `## Active Ward` section onto the
  child's prompt and appends the ward guard to its description while
  hosted.
- System-role agents (intent-analyst-agent S1): `registry.IsSystemAgent`
  names host-run steps (the intent analyst). `delegateDescription` omits
  them from the routing table and `delegateTool.Exec` refuses them typed
  (`ErrNotDelegatable`) whatever their description — they are never
  workers, even though they sit in the roster for Settings.
- Attribution (run-legibility): every durable payload carries `agent`
  and the bus event carries `Agent` + `ExecutionID` (`runInput.agent()`
  — "root", a named root agent, or the child's name; provider/model is
  provenance, not an agent). Assistant rows carry `Agent` and the
  model's `Reasoning`; the root execution's agent column is set at run
  start (`SetExecutionAgent`). A delegation is a Timeline node:
  `emitDelegation` persists + publishes `delegation_started` (agent,
  task, execution) before the child's steps and `delegation_completed`
  (usage read back via `store.ExecutionUsage`, duration, stored status)
  after them. Ward transitions are attributed through the per-session
  `runAttr` map (`setRunAttribution` at every run's start). `run.go`
  is the root wrapper around `runLoop`.
- Goal plans (`goal_plan.go`) are created from validated intent steps per
  root run. The host owns step lifecycle, gates starts on completed
  dependencies, persists revisioned snapshots, and permits revisions only
  to pending work. Delegation requires a plan step ID when a plan exists;
  `karta_plan_step` handles root-owned work. Step completion describes work
  lifecycle, not evidence verification. Empty plan snapshots clear the
  prior run's plan; unfinished steps are cancelled on exit.
- `parallel_scheduler.go` groups adjacent delegation calls within each
  tool round and bounds simultaneous siblings. Other calls keep their input
  order. Children share a cancellable side-effect gate: unclassified tools,
  shell and hooks serialize; the bounded GET tool may overlap. A second
  child writing the same ward path is refused. `delegation_queued` and
  `delegation_dequeued` use the provider call ID; the started and completed
  events carry that ID and the child execution ID. Set
  `delegation.max_parallel_children: 1` to restore sequential execution.
- Delegation truthfulness (operator decisions 2026-11-25): children
  share the ROOT's tool plane — builtins, memory, ward file/shell and
  the live MCP tools — bounded only by the agent's own `tools:`
  allowlist (`adapter.go`, the MCP guard no longer excludes children).
  `require_tool_use: true` on an agent (registry `AgentSpec`) makes the
  run loop nudge ONCE when the FIRST completion carries no tool calls
  (`toolUseNudge`, `runhelpers.go`): the answer stays in the
  conversation with the nudge as a user message; the next answer is
  final. The delegate fold-back appends host-verified deliverable
  receipts for the paths the task named (`deliverableReceipts`). The
  depth cap is `SetDepthCap` (`delegation.max_depth`, default 1 — the
  root delegates, children never; nesting stays off until raised).
  Assistant rows carry per-step usage (`usageOrNull`). `runhelpers.go`
  holds the loop's helpers (model cache key, offered-inventory executor,
  nudge text, usage, `emitToolCall`).

- **The ADK run path (engine-adk-spine, slice 0)** — `engine_loop: adk`
  (`Adapter.SetLoop`; default `legacy` until the delegation slice) runs a
  root as ONE `adk.ChatModelAgent` under `adk.Runner`; children still run
  the legacy loop via the delegate tool in this slice. `run.go` dispatches;
  both paths share `prepareRun` (`runsetup.go`: attribution, the
  durable-first `emit` closure, the model cache, the goal row) and
  `offeredTools` (`runhelpers.go`: the per-run inventory) and
  `budgetFor` (`runstate.go`).
  - `adkrun.go` is the driver: seeds the agent input from the store
    window (`seedMessages`/`rowsToMessages`; a child's is the task alone),
    composes the model input exactly like the legacy loop
    (`genModelInput`: system prompt, compaction summary, messages),
    consumes the runner's event stream, and decides every terminal state
    (`failRun`: cancelled / stuck / step bound / model error — the ADK
    calls no hook on error termination). The final and nudge rows are
    persisted HERE (only the driver knows a tool-free response is THE
    answer); intent rows in the persistence middleware.
  - Middlewares (each `adk.BaseChatModelAgentMiddleware` + the hooks it
    needs): `mw_budget.go` (tracker tick, extension events, the stuck kill
    as a typed `errStuck`, near-ceiling tool suppression via
    `state.ToolInfos`, the transient progress nudge — appended before the
    call, stripped after, never persisted); `mw_persistence.go` (intent
    row + `agent_step` after a tool-calling response; the tool-call
    wrapper: execute → `tracker.Record` → `emitToolCall`; refusals —
    hallucinated names via the ToolsNode's unknown handler, suppressed
    calls, tool-less runs — get the typed `ErrToolNotOffered` text as
    the result, are recorded and surface as rows/events exactly like
    executed calls); `mw_usage.go` (`WrapModel`: usage onto the run
    totals; slice 1 adds reasoning effort here).
  - `einotool.go`: `tools.Tool` → `InvokableTool` (an Exec error is the
    endpoint error; the wrapper turns it into the model-facing text). The
    ADK fails the run on a tool error — never return one from an adapter.
    `placeholderTool` keeps a TOOL-LESS run on the ReAct path: the ADK
    otherwise degrades to a single call with no tool node, so a
    hallucinated call would become the "answer"; the placeholder is never
    offered (ToolInfos emptied) and never executes (refused).
  - `require_tool_use` on the ADK: a tool-free completion IS the terminal
    state, so the one nudge is a CONTINUATION run seeded with
    [history, answer, nudge] under the same execution (`runAgent`); the
    nudged non-answer is persisted as the `msg-nudge-` row with
    `ToolCalls "[]"` exactly like the legacy loop.
  - Gate-driven refinements (terra, two passes): the driver checks
    `ctx.Err()` after a successful agent run before accepting an answer
    (a late answer after Cancel is never the run's success — legacy
    post-Generate parity) and the nudge branch never consults the context;
    the nudge continuation inherits the REMAINING iteration budget
    (`MaxIterations = steps - calls`); refusal rows pair with their own
    call IDs (`runState.pendingID`: a per-name queue — sequential
    execution makes the order deterministic); the LIVE tool plane decides
    per call, exactly like the legacy per-step inventory: the model-facing
    list is re-derived every call (`budgetMW.refresh`), and every call —
    compiled name or not — executes through `persistenceMW.execute` →
    `execOffered` against the current plane (a tool removed, replaced or
    added mid-run is refused / the replacement runs / runs; an empty plane
    advertises nothing and refuses everything); `delegateTool.Exec`
    re-reads the registry (`refreshed()`): a hot-reload during a long run
    cannot leave a dropped agent invocable; `emitToolCall` gives the
    durable row and the published event ONE id (the row used to mint its
    own); progress nudges fire only while tools are offered (legacy
    parity — `Nudge` flips the tracker's warning flags); a root's
    `require_tool_use` nudge rides ONE call (`runState.stripMsg`, removed
    by pointer identity — the state carries the instruction prefix, and a
    user may type the same words).
  - Tests: `TestContractSuiteADK` runs the shared conformance suite on
    this path (same fixture, `suiteFixture(t, LoopADK)`); `adkrun_test.go`
    pins the surviving loop behaviors (row/event order + usage +
    attribution, hallucinated-tool refusal, the nudge continuation, the
    transient nudge, the stuck kill at call 11, the step bound at the
    ceiling, the suppressed-call refusal; the gate cases: cancel during
    the model call never completes, a nudged run shares the ceiling,
    refusals pair with their own call IDs, the delegate tool reads the
    live registry, the inventory follows it, the nudge rides one call,
    execution follows the live plane (removed/replaced/added), every
    event is durable before publication — checked at bus delivery). Test
    fakes implement only `Generate`; `baseModelOf` widens them to
    `model.BaseModel`.

- **The context budget (engine-adk-spine slice 1)** — `RunOptions`
  (`SetRunOptions`, applied by the daemon from config) configures the kernel compaction bridge and the effort seam;
  the glue lives in `contextbudget.go`, the wiring in `runOnce`
  (`adkrun.go`). Middleware preserves exact tool evidence for the budget
  guard. The compaction policy rejects loss of protected instructions or
  source evidence; the guard reports when the request cannot fit.
  - Tool evidence is not truncated or cleared before model dispatch.
    If the exact prepared request exceeds the model input limit, the request
    budget guard stops before dispatch and asks for a larger context or a
    narrower task. Delegation handoffs remain bounded separately.
  - `request_budget.go` preflights the fully prepared ADK messages and actual
    offered tool schemas at `mw_usage.go` (both Generate and Stream). It
    uses the daemon's model input ceiling after output reserve, with an
    estimate rather than provider token accounting. An over-budget call
    fails before dispatch; there is no retry or tool replay.
  - `skill` (progressive injection, `skills.injection: progressive`, ADK
    path only): the `karta_skill` tool offers exactly the analysis's
    recommended, provisioned skills (`GoalRequest.Skills`, set by the
    intent wrapper when the analysis ran; a non-nil empty list = every
    provisioned skill — decision D3; nil = no analysis → no skill tool).
    The middleware injects the tool at `BeforeAgent`, so it is FOREIGN to
    the user's plane: the budget's `refresh` captures such names once
    (`runState.foreign`) and keeps their tool infos, and
    `persistenceMW.execute` runs them through their own endpoint (an
    out-of-scope skill is a typed tool error the run survives, surfaced
    as a tool_call row/event). `tools: []` (an explicit no-tools
    inventory) gets neither `karta_skill` nor `karta_read_file` — the
    slice-0 invariant holds for engine extras. The `karta_` prefix is
    RESERVED for engine tools and ENFORCED at the tool-plane boundary
    (`withoutReserved`; the drop is reported once on the stream).
  - In-run compaction is the constitution's thin bridge (`mw_compaction.go`),
    NOT Eino's summarization middleware (gate G4 F1): the policy is
    `shards/engine/compaction` behind `domain.Compactor`, bound per run by
    `SetCompactorFactory` (`compactorFor(provider, model)`); the bridge
    converts state to `domain.Message` (tool calls rendered into the
    transcript, token estimates attached), asks `ShouldCompact` against
    `RunOptions.SummarizeAt`, and on a pass keeps the instruction, inserts
    the ONE summary (previous summaries fold), and keeps the structured
    tail verbatim — then emits one durable-first `compaction_triggered`
    event with `CompactionStats`. A skipped/blocked pass is an
    `agent_step` line, never a run failure. Which model summarizes is the
    policy's business (`compaction.summarizer` overrides the run's model);
    PreCompact hooks are honored by the policy but the daemon has no
    `HookRunner` yet (G5 R2-1, recorded).
  - Reasoning effort (D5): `reasoning_effort` on the agent spec rides
    every ROOT model call of the run as the OpenAI-compatible
    `reasoning_effort` option (`withEffort`, appended in `WrapModel` —
    the one seam where call options are composed). The option is the
    adapter's `effortOpt` field (`DefaultEffortOption`); tests substitute
    a recorder on their own adapter. The summarizer's effort is the
    policy's business (not forced — D5's `none` waits for the per-model
    verification, task 2.4).
  - Tests (`contextbudget_test.go`): cap + BYTE-range re-read of the
    exact original + offload cleanup, reader/writer confinement (escapes,
    symlinks, traversal, a canonical root), reserved names, skill on
    demand (scoped, fallback, out-of-scope typed error, observable; none
    without analysis or with `tools: []`), the compaction bridge (event +
    stats, structured tail intact, a blocked hook), effort per agent,
    `clampRange` edges.

- **Slice 2 — delegation on the spine (decision D1)**: on the ADK loop
  `inventory()` offers ONE task tool per delegatable agent —
  `delegate_<agent>` with `{task}` (`perAgentDelegationTools`,
  `delegateToolName`: the `delegate_` prefix is what the UI recognizes as
  a delegation; an agent literally named `agent` would collide with the
  dispatch name and is not offered as its own tool). The legacy loop keeps
  its single `delegate_agent` dispatch tool. On the spine the dispatch
  name stays CALLABLE as an alias for prompts that still use it:
  `persistenceMW.execute` routes it to `dispatchDelegate` when the run
  may delegate. Both shapes share `delegateTool.Exec` — the validation
  (unknown / system / undescribed agents typed), the child execution
  record, `delegation_started`/`completed`, deliverable receipts and the
  parent-attribution restore are unchanged.
  - `runChild` runs the delegated child on the engine's run path: the
    spine when it is the loop (`runAgent` — children get the caps, the
    skill tool, in-run compaction and their `reasoning_effort`: tasks
    2.3b), the legacy loop otherwise. Children are separate agent runs
    driven by their own driver loop inside the tool call (NOT
    `adk.NewAgentTool`, which would fold child events into the parent's
    stream and bypass the driver's terminal handling); their steps
    surface in the parent's stream as delegation-kind events through the
    same emit closure, their rows persist under the child's execution.
  - `engine_loop` defaults to `adk` (config + `New`); the legacy path is
    exercised explicitly by `TestContractSuite` (`suiteFixture(t,
    LoopLegacy)`) and by the legacy-only dispatch test; every other
    adapter test now runs on the spine.

  - Wire-name collisions (gate G7 F1): two agent names can map to one
    `delegate_<…>` name (`a.b` and `a_b`), and "agent" maps to the
    dispatch name — such agents get NO tool of their own; `inventory()`
    returns them as `collided`, the driver reports them once on the
    stream, and they stay reachable through the dispatch alias. Every
    delegation return uses the same body/receipt/advisory split. The raw
    row stays unchanged; the bounded view is saved by occurrence after
    PostToolUse and used by both loops on replay. Historical missing
    provenance can stop continuation because later text may repeat it.
    `karta_read_delegation` currently returns a fixed unavailable error
    without reading raw bytes: source and recipient closure is not yet
    sufficient to authorize disclosure to hooks or models.
    A hallucinated `delegate_<unknown>` is refused naming the delegation
    tools that ARE offered.
- **Hooks (hook-runner)** — `SetHookRunner` wires `shards/engine/hooks.Runner`;
  `hooks.go` holds the seams: `runHook` (run + emit; a runner error is a
  warn), `emitHook` (durable-first `hook_decision` with the decision —
  its `context` names the hooks and carries the event payload — attributed;
  a child's decisions surface as delegation-kind events), `finishRun` (the
  ONE exit of every run on both loops: SessionEnd for roots, then
  `FinishExecution`), `sessionStart` (prepareRun, roots). THE tool-call
  seam is `executeTool` — used by the spine's tool wrapper
  (`persistenceMW.execute`) AND the legacy loop: PreToolUse before every
  executed or refused call (a block never executes; the model sees the
  reason as `error: blocked by hook: …`, recorded like a refusal) and
  PostToolUse after it with the output (a block replaces the MODEL-FACING
  result only; the durable row keeps the real output). `delegateTool.Exec` raises
  SubagentStop after the child returns (advisory: block/warn appends
  `Hook — <reason>` to the fold-back, or to the error when the child
  failed). The compaction bridge (`mw_compaction.go`) raises PreCompact
  through `runHook` BEFORE asking the policy — the ONE emitting seam; the
  policy has no hooks of its own. `runHook` executes the roster under an
  UNCANCELLABLE context — each hook bounded by its OWN manifest timeout,
  no aggregate cap (a slow earlier hook must never downgrade a later
  blocking one) — but STREAMS on the run's own cancellable ctx (a
  vanished consumer can never wedge a full channel). A PostToolUse block
  replaces the model-facing result on both paths (the legacy root
  overlays it on the rows it re-reads: `blockedResults`).
  Tests: `hooks_test.go` with the real runner over manifests in a temp
  dir (both run paths; the roster executes uncancellable under each hook's
  own timeout, streaming stays cancellable).

Independent early review requires host-issued native-fetch receipts and a
single, durable original-goal user message. Continuations and runs with any
accepted steer do not use automatic early stopping until their complete intent
can be bound to the review. Steering is serialized with the verdict so an
accepted message cannot be missed by the stop decision.
Streaming and non-streaming provider requests have no implicit model timeout.
An explicitly requested model timeout applies to opening and consuming a
stream; the stream closes its provider reader and releases the deadline when
it terminates. Ordinary run cancellation is retained separately.
Queued user steering is written as one atomic batch before injection. A write
failure stops the model turn instead of presenting unrecorded instructions.
Acceptance first saves the submitted text in a replayable typed queued event;
the run-scoped queue retains that submission ID and uses it as the eventual
transcript row ID. Transcript persistence is preparation, not proof that a
provider request was dispatched. A successful model response or first stream
chunk records dispatch only for an unchanged message in that request; model
errors are unknown and do not prove whether the provider saw the instruction.
On normal run cleanup, entries still queued receive correlated undelivered
events. Missing terminal events, such as after a crash, remain unknown.
Generic child results without source provenance mark the child and its
ancestors. Matching result hooks cannot receive subsequent handoffs in the
shared run because source-derived text can reach siblings. This live-run
guard also checks matching pre-tool hooks on delegation inputs; it is not
replay proof or a general guard for other tool classes.
When a saved exact handoff or its tracked nested proof lacks its candidate
manifest, the parent stops rather than silently treating its receipt as the
complete result. Round-level snapshot and finalization remain separate gaps.
Round persistence failures stop the parent; source-validation and snapshot
fallbacks remain open.
Round capture and storage limits stop with a narrower-task message. The
current 4 MiB capture cap can still be smaller than a model's usable context.
If a finalized handoff contains source views and hook-free review cannot be
proven, the parent stops; full-evidence hook review is not implemented yet.
Reconstructed messages retain occurrence-specific row IDs; unbound matching
messages during replay fail closed. ADK binds live results only beside their
original model intent and a complete host-recorded batch. Prior attempts are
checked against their own bounded intent audits and reauthorized source views;
unsupported tool provenance and the call-ID fallback remain open.

## Harness entry point (deadcode allowlist, by name)

The tree's one unreachable name is here: `readFileTool.Def`
(`contextbudget.go`) — the `.Def` method that satisfies `domain.Tool` by
delegation, which deadcode cannot see through dispatch. It is the whole
allowlist in `scripts/hygiene-gates.sh` (which also fails if the line ever
stops appearing). A name nothing calls and no root will call is deleted,
never listed.
