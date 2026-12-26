# shards/engine/intent

The pre-execution intent middleware for ROOT goal runs: a deterministic
router (pure greetings bypass), the **intent-analyst agent** — a
registered system agent making one validated decision per run with token
accounting and a started/terminal event trail — and the engine decorator
that injects the Task Analysis context and the complexity step budget.
Chat and child runs are NEVER analyzed. Decision document:
`docs/architecture/intent-analysis-enhancement-plan.md` (S1 =
intent-analyst-agent).

The runtime adds the goal-plan response protocol to the selected rubric.
Optional plan steps are bounded and checked for duplicate IDs, unknown or
cyclic dependencies before they are passed to the engine. The host owns
lifecycle state; a model response cannot mark a step complete.

## The intent-analyst agent (analyst.go)

`AnalystAgentName` is the registry's reserved `intent-analyst`
(`registry.IsSystemAgent`): a seeded, user-owned `AgentSpec` (tools: [],
max_depth: 0) that Settings lists, the engine never delegates to, and
the analyst never catalogues for itself. The spec binds two things per
run: the **rubric** (an inline body carrying all four slot markers →
the prompt the spec references → the seeded `intent-analysis` prompt →
the embedded `default_prompt.md`; any broken candidate falls through)
and the **model override**. `Settings` is the daemon-managed
`~/.zbot/config/intent-analysis.json` (provider, model,
reasoning_effort, deadline_seconds, max_attempts) read PER RUN; no
token knobs.

## The decision (analyzer.go)

`Analyzer.Analyze(ctx, goal, packet, provider, model, Limits)` returns a
`Decision` (contract + attempts + tokens + prompt size + trimming
flags) or a typed `AnalysisUnavailable` — never a tool loop. ≤
`MaxAttempts` CORRECTION-FEEDBACK completions (default 3); an explicit
settings deadline is honored, and no deadline is imposed by default; validation against the packet's
ID sets with a last-parsed fallback. The analyst asks for
`reasoning_effort=low` — a classification, not a reasoning task — only
where the model itself lists it (`Config.EffortLevels`: the bound
model-metadata vendor's declaration, `shards/engine/modelsdev`; unknown
= the provider's default); an explicit setting goes to every model.
Until 16 this was a rule on the provider's NAME (`zai`) and a model
prefix — a fact web-searched once and frozen. The daemon (daemon/boot)
warns when an agent's declared effort is not among its pinned model's
levels.

**Limits are the model's own** (`Limits{ContextWindow, Source,
OutputLimit}`, resolved by the daemon through the one chain in
providers.ResolveWindow: the operator's file → Ollama's report → the
bound model-metadata vendor → the residual table → the catalog's
 cross-vendor minimum → the 128K default). The request carries
`max_tokens` = the bound vendor's declared output limit when known
(`Config.OutputLimit`), else the window — an input bound, not an output
cap. The
composed prompt is measured (~4 chars/token) and the per-kind packet
caps (`DefaultCaps` 20/20/20/64, caps.go) shrink ONLY when it would
exceed `window − OutputReserve(4k)` — `Caps.Shrink` scales
proportionally to the floors, then the request echo gives way;
`Decision.Trimmed` records it. A known window ≤ the reserve, or a rubric
that alone exceeds the budget, is a typed failure before any call; the
correction block's size is reserved up front and every attempt
re-measures. A failure after billed attempts still returns the spent
`Decision` (tokens/attempts ride the failed event and the row). One robustness exception: a provider 4xx (`ErrRequestRejected`)
retries the SAME attempt once without max_tokens (`MaxTokensDropped`)
— a provider whose output cap is below what was asked would otherwise
lose analysis entirely. Usage rides the optional `UsageCompleter` seam (the
daemon's llmCaller); plain fakes read as zero.

## The wrapper (wrapper.go + analysis.go)

`RunGoal` (the wrapper is ALWAYS installed — the kill-switch only
disables analysis): ward orchestrator model (`applyOrchestrator`, returned) →
persona → analysis or bypass → sanitize → composed prompt → engine.
Model precedence (`analysisTarget`) is ONE chain: the ward's model when
a ward orchestrates, else the Settings card → agent spec `model` →
config.yaml `intent_analysis.model` → the run's model → a named agent's
own `model`. Events go
through `Config.Emit` (the daemon's durable-first path):
`analysis_started` then exactly one terminal kind —
`analysis_completed{contract, tokens, ms, attempts, trimmed}`,
`analysis_bypassed{reason}`, `analysis_failed{reason, attempts}` —
emitted BEFORE the run when the session id is known (an ad-hoc run's
terminal event waits for the engine-assigned id). Every analysis event
is attributed: `Agent: intent-analyst` + the analyst's execution id
(a bypass is the wrapper's call about the ROOT run: agent root, the
root execution id). The dedicated
execution row opens through `Config.BeginAnalysis` (the daemon's
`store.CreateAnalysisExecution`, parented under the root) and closes
through `Config.FinishAnalysis` with the status and token usage.
`TestAnalysis(ctx, goal)` is the Settings card's probe: the same
pipeline, no session/row/events; `PacketEstimate` sizes the default
packet for the derivation line.

## The context packet

`packet.go` builds the analyzer's context: the FULL host roster
(registry skills/agents/MCPs + ward vault, system agents excluded) with
descriptions, ranked by the semantic recall's per-kind hit order,
capped 20/20/20/64 (`DefaultCaps`), with the user request embedded as
escaped advisory data.

## Boundaries

- Decorates `domain.AgentEngine` from the OUTSIDE; never imports the
  engine package, server, client code, or `providers` (the window
  arrives through `Config.Window`; usage through the Completer seams).
- Analysis never executes tools and never browses.

## Key entrypoints

`Router.Bypass`, `(*Analyzer).Analyze`, `(*Wrapper).RunGoal`,
`(*Wrapper).TestAnalysis`, `Packet.Ranked/Capped`, `ReadSettings`. The
living spec is `openspec/specs/intent-analysis/`.

- `Wrapper.ProgressiveSkills` (engine-adk-spine D3; set by the daemon
  when `skills.injection: progressive` AND the engine loop is `adk`):
  the composed prompt NAMES the recommended, provisioned skills
  (`sysprompt.SkillsProgressive`, `TaskAnalysisProgressive`) instead of
  inlining bodies, and the names ride `GoalRequest.Skills` so the
  engine's `skill` tool offers exactly those. False keeps the bodies
  (`sysprompt.Skills`) — the legacy loop and `skills.injection: bodies`.

- Research continuations use the durable original goal and a bounded advisory
  intent summary without rerunning the analyst or importing historical model
  assignments. A first-goal claim is released if the run fails before start.
