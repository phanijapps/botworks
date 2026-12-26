# einohand — a second engine for Karta

> **Provenance.** Planned by `gpt-6.2-sol` (read-only, `shards/engine/eino` as the reference
> implementation); audited against the code by `glm-5.4` (44 claims: 39 confirmed, 5 corrected,
> 0 unverifiable — verdict "proceed after fixes"); the fixes below applied by the parent, each
> re-read in the code. This file is the reference for the whole sequence, **19–23**; change 19
> implements §10's first row. Amendments v3 below re-cut it for the tree after 18.

## 0b. Amendments after change 18 (v3) — the tree as it is now

1. **Where it lives.** Engines are their own modules under `engines/` (18): einohand is
   `engines/einohand`, module `zbot/engine/einohand` — not `shards/engine/einohand`. Wherever
   §2–§10 say `shards/engine/einohand`, read `engines/einohand`.
2. **No rule changes.** Go-rules 5.1 already admits any engine under `engines/`, and 6.6 already
   measures an engine's closure (zh + shards + itself); `ENFORCED_ENGINES` gains `einohand` when
   the package lands. Amendment 1 and §8's amendment text are done — strike them.
3. **No runtime switch.** The owner chose build-time selection (the owner's decision, 2026-12-07): no `engine: einohand`
   config value. The default build contains `eino` only; a `-tags einohand` build contains
   `einohand` only. §8 is rewritten below. The `engine` / `engine_loop` config keys are not read
   by an einohand build (documented in 23).
4. **The promise, in the owner's model.** An engine is a chess engine behind one protocol
   (the `AgentEngine` seam, the event kinds, the rows, hooks, allowlists, grants, the
   shards). What MUST be the same is the protocol — §1's KEEPS, each with its test, and
   `contracttest` (the suite the first engine passes). What MAY differ is the inner workings —
   §1's DROPS stay, each with the operator's loss stated, and are legitimate precisely because
   engines differ inside. The daemon treats an engine's extras (evidence review, synthesis
   retry) as optional for einohand runs (§8, §9).
5. **The sequence renumbered:** 18→**19** (the seam), 19→**20** (shell + skills), 20→**21**
   (the view), 21→**22** (threads + feeds), 22→**23** (the build-time product). Task numbers
   shift with them (18.4 → 19.4, 19.3 → 20.3, 22.1 → 23.1 …). The owner's decisions stand:
   skill bound 2,048; the real command is shown to the person; selectable only in the last
   change.

### §8 as it now reads — mounting at build time

The composition root (`daemon/boot`) is the only code outside `engines/` that names an engine's
concrete type — today 22 references, all to `eino` (18 kept them behind three assertions). In
**23** they are consolidated into ONE tagged wiring file per engine — `engine_eino.go`
(`//go:build !einohand`) and `engine_einohand.go` (`//go:build einohand`) — each offering the
same three things to the shared recipe: construct and mount the engine on the
`domain.AgentEngine` slot; apply the engine's own knobs (the eino file keeps its evidence
reviewer, history admission, local fallback and restricted admission; the einohand file has
none of those and says so); and the engine-specific routes' availability (synthesis retry and
evidence review keep their HTTP routes and answer the documented `unavailable` under
einohand). Build targets: `build:agent-jk` unchanged (eino only), `build:agent-jk-hand`
(einohand only), the headless daemon likewise, `verify` lint and gates over both builds, the
conformance suite against both binaries. Rule 6.6's closure check holds for both builds; a
tagged-out engine must not be reachable from the binary (`go list -tags` under each tag).

## 0. Amendments applied after the audit

1. **Rule 5.1 first.** The Eino-isolation amendment (`docs/development/go-rules.md:145–147`,
   `scripts/gates.sh:80–83`, the root `AGENTS.md` map, `shards/engine/AGENTS.md`) and the new
   package's `AGENTS.md` land in **18.1**, with the first Eino-importing file — every commit
   from 18.1 on is green under `task gates`. (The draft scheduled them in 22.1.)
2. **The registry's skill bound.** `skillCapacity = 256` (`shards/engine/registry/names.go:66`)
   refuses creates past 256 and turns hand-edited overflow into load errors — U6's ~1,000 is
   impossible without raising it. 19.3 raises it to **2,048** — the owner's decision, 2026-12-07 —
   with a load test of 1,000 skills (zero load errors) and a `config-registry` delta.
3. **UI dependencies named** (22.2, with ACs): the context meter's exact line formats
   (`agent-jk/ui/src/features/chat-stream/context-meter.ts:20–21`:
   `engine: thinking · context N est · budget M`, `engine: reclaim A -> B est`); the `session`
   terminal text pattern (`live-activity.ts:53`); `steps.ts:71` renders `Ran <command>` for a
   `shell` call and has no `bash` case; whether `LiveNarration` shows the label.
4. **Skills are registry-scoped.** `skill search` / `skill show` resolve against the live
   registry filtered by the run's allowlist, not the `GoalRequest.Skills` subset (the analysis's
   picks); the ≤8 / dedup / lexical normalization at the analyzer boundary is switched on only
   by the einohand recipe (a `Wrapper` config field), so eino stays the control.
5. **An implicit DROP made explicit** — see the promise list: evidence listing, requirement
   assessment and in-run synthesis are not offered.
6. **Evidence corrections:** FreeHand's `tool_specs()` DOES require `description`
   (`FreeHand/src/freehand/runtime/agent.py:273–296`); `intentpiece` and `recoverypiece` consume
   the concrete `*einoengine.Adapter` slot (`shards/engine/intentpiece/intentpiece.go:35–54`,
   `recoverypiece/recoverypiece.go:39–58`); the feed-audit row is at
   `shards/engine/store/child_feed_audit.go:27`; the thing einohand avoids is the ADK skill
   middleware's empty-allowlist fallback, which lists EVERY provisioned skill
   (`shards/engine/eino/contextbudget.go:190–240`).
7. **Specified:** a `description` that merely echoes the command is replaced by a neutral label
   in live activity; the bounded-run interface for the ward shell lives in `zh/domain` (the
   engine shard cannot import `agent-jk/wardtools`).
8. **Minor:** `env`, `nohup`, `exec` and backticks are listed as unmediated with `sudo`;
   the conformance harness selector variable is named `__ENGINE__`; `compaction.tool_result_cap`
   (a live 12 KiB cap) does NOT apply to einohand's shell preview (50 KB) — stated in 19.1;
   prune and revert report through `CompactionStats.Strategy` values `prune` and `revert`.
9. **Added by the parent — the engine-contract suite.** `shards/engine/seams/contracttest`
   (`Suite(t, fx)`, `CheckFoldBack`) already pins the streaming and fold-back contract every
   engine must keep; the eino adapter runs it in `adapter_test.go:273`. einohand runs it in
   **18.4** (`TestEinohandContractSuite`), so the seam is proven by the existing suite, not
   only by its own tests.
10. **Transparency — the owner's decision, 2026-12-07: show the real command.** §9's "never
    render raw commands" goes beyond today's product (the `shell` tool's card shows the command
    — `steps.ts:71`) and beyond FreeHand (whose desktop shows what ran). The rule that applies:
    the `description` is the label everywhere live (activity, narration, notifications, exports);
    the command and its bounded output stay visible to the person in the tool card, exactly as
    `shell` is today; nothing is mirrored into Timeline-facing metadata. Where §9 says otherwise,
    this amendment wins.

Planning baseline: Karta `8b413a5`, FreeHand `67dfee3` (read-only checkout); the `zbot-18` proposal is superseded. Paths below are repo-relative; `FreeHand/` denotes reference code. Test names and new files in this plan are proposed, not claimed to exist. **IMPORT** means reuse a kernel/domain service or pattern-independent API; **REBUILD** means implement against that seam in einohand, not call or fork the existing adapter; **DROP** means deliberately omit from einohand only. `eino` remains the default and its existing behavior remains the control.

## 1. Promise checklist

**Keep**

- Constitution 1–3: existing local home, wards and keyring boundaries; no new telemetry/refresh/network client; no API additions or core-to-product imports (`AGENTS.md:26–70`). Verify a throwaway home, no vault/egress side effect at boot, and unchanged generated clients. **TestEinohandSelection**
- Constitution 4: every step, tool attempt (including refusals), delegation transition, hook decision and compaction attempt has a durable attributed event before publication. **TestEinohandDurableEvents**
- Independent, bounded Eino research driver, one model schema for root and child; cancellable runs, steering, provider routing, one configured first-answer nudge, accurate outcome and usage. **TestEinohandEngineSeam**
- Inner-name allowlists, local-only and depth/role policy; PostToolUse receives the typed result, and host-only approvals run only after allowance. **TestEinohandInnerPolicy**
- Ward-only raw shell with explicit bounds; never advertise builtins; live and replayed Timeline show the human label, not the command. **TestEinohandWardShell**, **TestEinohandProductContract**
- Ranked, bounded skills at analysis and command time; no extra schema or prompt composer. **TestEinohandSkillDiscovery**
- Budget check over the actual request; append-only model-pruned view, not transcript mutation; rollback and deterministic reload. **TestEinohandContextView**
- Synchronous child threads, bounded parallelism/fold-back, advisory SubagentStop, existing feed permissions and plan/event wire shapes. **TestEinohandDelegationThreads**, **TestEinohandSessionState**

**Drop**

- Exact-evidence replay and per-call *historical* re-authorization (`shards/engine/eino/history_policy.go`, `history_*.go`): no exact continuation of old tool evidence, no retry-from-research guarantee. Start a fresh request from safe conversational history and the accepted einohand view; current calls are still authorized. **TestEinohandContextView**
- Handoff admission/deliverable receipts (`shards/engine/eino/delegation_handoff.go`, `handoff_round.go`): child replies are attributed findings, not certified evidence or proof that work occurred; no admitted-handoff cards or receipt exports. **TestEinohandDelegationThreads**
- Per-recipient MCP histories/tombstones (`shards/engine/eino/history_mcp_recipients.go:14`) and ward-read receipts (`shards/engine/store/ward_read_validation.go:38`): no durable re-read by receipt, stale-recipient explanation or recipient-bound evidence reconstruction; omit prior sensitive results from later model context rather than silently approving them. Current MCP/ward authorization and visibility remain. **TestEinohandInnerPolicy**, **TestEinohandContextView**
- Legacy loop and its tool-round scheduler: no legacy runtime fallback; one new driver with only the scheduling needed for synchronous thread fan-out. Daemon cron is a client of the wrapped seam, not the dropped scheduler (`daemon/boot/boot.go:372–382`). No new detached delegation or peer messaging. **TestEinohandEngineSeam**, **TestEinohandDelegationThreads**
- `clock.now`, `echo` and all other builtins, including through mediated discovery; no extra skill schema, automatic exact-summary admission or historical get-by-ID tool. **TestEinohandEngineSeam**, **TestEinohandContextView**
- Evidence listing, requirement assessment and in-run synthesis (`karta_evidence_list`, `karta_assess_requirement`, `karta_request_synthesis` — `shards/engine/eino/runhelpers.go:219–224`, `goal_evidence.go:18,57`): plan criteria are work status, not assessed against approved excerpts, and the `evidence_review` frame never appears in an einohand run. **TestEinohandDelegationThreads**

## 2. Package layout

All paths in this table are under `engines/einohand/` (amendment v3.1) — its own module, `zbot/engine/einohand`. An explicit driver over Eino chat messages/model calls is preferred to carrying the reference ADK middleware stack; use its model clients and streaming semantics, not its request mutation as storage. One dependency constructor, one set of run-owned state. No runtime import of `zbot/shard/engine/eino`.

| New file | Responsibility | Estimated LOC |
|---|---|---:|
| `AGENTS.md` | Ownership: separate Eino engine; public constructor and AgentEngine seam; current-call policy and command boundary; model view vs canonical rows; no access to product paths; source-named tests and how to run them. | 38 |
| `goal_engine.go` | Constructor, dependency contracts, root admission, session reservation, Cancel/IsLive/Steer/Resume, shutdown. | 270 |
| `goal_driver.go` | Iteration, steering drain, one nudge, request/result join, outcome and usage. | 300 |
| `model_requests.go` | Eino provider construction, routing/fallback, one schema, input guard and request accounting. | 285 |
| `run_records.go` | Typed store writes and persisted-first events, telemetry, safe call descriptors. | 280 |
| `bash_schema.go` | Exact external schema, validation, stable safe result envelope. | 125 |
| `karta_command.go` | One strict parse, verb registry and permission-aware discovery. | 285 |
| `capability_dispatch.go` | Per-run inventory, inner hooks, ward routing, typed approvals. | 310 |
| `skill_discovery.go` | Scoped search/show against injected ranked skill search and live registry. | 130 |
| `context_projection.go` | Pure view staging/projecting; request acceptance, CAS, revert and recovery. | 300 |
| `delegation_thread.go` | Admission, child construction, attribution, result folding and stop hook. | 305 |
| `delegation_round.go` | Parsed grouping, bounded joins, queue events, mutation barriers. | 190 |
| `goal_plan_state.go` | Host-validated advisory plan/progress events, no evidence certification. | 220 |
| `session_feed.go` | Session-state commands and attribution; staged repost. | 230 |
| `goal_engine_test.go`, `run_records_test.go` | `TestEinohandEngineSeam`, `TestEinohandDurableEvents`; real SQLite, fake model and bus. | 260 / 200 |
| `capability_dispatch_test.go`, `karta_command_test.go` | `TestEinohandInnerPolicy`, `TestEinohandCommandRouting`, `TestEinohandWardShell` (fake ward), body/approval policy. | 290 / 285 |
| `skill_discovery_test.go`, `context_projection_test.go` | `TestEinohandSkillDiscovery`, `TestEinohandContextView`; ranked fixture, forced rejections and reload. | 245 / 325 |
| `delegation_thread_test.go`, `session_feed_test.go` | `TestEinohandDelegationThreads`, `TestEinohandSessionState`; concurrent and blocked paths, full attribution. | 310 / 230 |

Outside package: narrowly add `store/context_view.go` and migration/integrity tests; extend resource search and intent data seams; extend ward shell cleanup in its owning package; update config/boot/pieces, wire projection and acceptance tests in §10. No generic names (`scripts/gates.sh:44–50`), no handwritten non-test file >500 lines (`:29–42`), every package has tests and `AGENTS.md` (`:58–68,114–119`). Pass caller contexts; only a short, bounded cancellation-detached context for terminal persistence, no new background roots (`:50–56`).

## 3. Obligation map

References are today's code unless labeled **new**. The six engine methods are the complete interface (`zh/domain/engine.go:11–36`). UI and event rows below distinguish domain payload from what actually reaches the client.

| Method | Reference | einohand | Proof |
|---|---|---|---|
| `Name` | `shards/engine/eino/adapter.go:193` | REBUILD: `einohand`, forwarded by the wrapper. | TestEinohandSelection |
| `RunGoal` | `shards/engine/eino/adapter.go:168–183,200–295`, `run.go:15–44`, `adkrun.go:29–97`, `runsetup.go:36–145`, `execution_telemetry.go:138–153` (same dir) | REBUILD bounded root/worker lifecycle, actor/model resolution and fallback only before effects, call budget, nudge, one execution per admitted run; IMPORT registry/store/modelrouting. No new credential path. | TestEinohandEngineSeam |
| `Resume` | `shards/engine/eino/run_lifecycle.go:21–24`; `daemon/server/engine_handlers.go:378–380`; `zh/domain/engine.go:86–104` | REBUILD parity for waiting-run Resume (unsupported, existing 501); separately reload latest accepted view on a follow-up `RunGoal`, not a suspended process (§6). | TestEinohandContextView, TestEinohandProductContract |
| `Cancel` | `shards/engine/eino/run_lifecycle.go:10–19` | REBUILD idempotent idle cancellation; cancel/join child/model/tool and close once. | TestEinohandEngineSeam |
| `IsLive` | `shards/engine/eino/steer.go:244` | REBUILD live reservation shared with Cancel/Steer; no queued stale state trusted after shutdown. | TestEinohandEngineSeam |
| `Steer` | `shards/engine/eino/steer.go:152–223` | REBUILD queued, bounded input at safe turn boundary; emit delivered or undelivered with existing steering shape. Not a new model call. | TestEinohandEngineSeam |

| Event kind(s) | Reference | einohand | Proof |
|---|---|---|---|
| `session`, `agent_step` | `shards/engine/eino/runsetup.go:36–76,133`; `hooks.go:446` | REBUILD opening, steps, closing/status, steering; same row/live IDs. | TestEinohandDurableEvents |
| `tool_call`, `hook_decision` | `shards/engine/eino/runhelpers.go:98–137`, `hooks.go:56–73,111–240` | REBUILD inner tool identity and visible label, child attribution; durable refusal/decision without leaking arguments. | TestEinohandDurableEvents |
| `delegation`, `delegation_queued`, `delegation_dequeued`, `delegation_started`, `delegation_completed` | `shards/engine/eino/runhelpers.go:121–133`, `parallel_scheduler.go:185–189`, `delegation.go:276,367–418` | REBUILD child-attributed thread activity and lifecycle; queued only when actually waiting, exactly one completion per accepted child. Do not replace a durable child `tool_call` with only a live `delegation`. | TestEinohandDelegationThreads |
| `compaction_triggered`, `execution_telemetry` | `shards/engine/eino/adkrun.go:419`, `execution_telemetry.go:138–153,238–247` | REBUILD view prune/revert observability using existing stats; typed phases/termination/usage. | TestEinohandContextView, TestEinohandDurableEvents |
| `goal_progress`, `plan_created`, `plan_updated`, `plan_step_started`, `plan_step_completed`, `plan_step_failed`, `plan_step_cancelled` | `shards/engine/eino/goal_progress.go:46–53`, `goal_plan.go:52–65,104–110,183,245` | REBUILD advisory host plan/progress lifecycle; no synthetic “verified evidence” from a successful exit or child text. | TestEinohandDelegationThreads |
| `analysis_started`, `analysis_completed`, `analysis_bypassed`, `analysis_failed` | `shards/engine/intent/analysis.go:30–89`; `wrapper.go:235` | IMPORT unchanged wrapper lifecycle. | TestEinohandProductContract |
| `ward_entered`, `ward_created` | `shards/engine/eino/wardtools_bridge.go:116–142`; `daemon/boot/chatplane.go:61` | IMPORT ward transitions; REBUILD research attribution and sticky ward wiring. | TestEinohandWardIntegration |
| `alaya_tool_invoked`, `chat_delta` | `shards/memory/alaya/events.go:24`, `daemon/chat/delta.go:81` | IMPORT owning emitters; lean chat keeps its own delta lifecycle. | TestEinohandProductContract |
| `post_created`, `follow_granted`, `post_reposted`, `post_pinned`, `post_closed` | `shards/engine/store/session_state_write.go:108,200,238,251–271` | IMPORT committed writer events; metadata only; do not double publish. | TestEinohandSessionState |

| Store rows/families | Reference | einohand | Proof |
|---|---|---|---|
| `sessions`, `executions`; `guarded_child_feed_audits` | `shards/engine/store/store.go:64–87`; `guarded_child_execution.go:6–42`; `events.go:125` | IMPORT SQL/session/ward sticky state and guarded child constructor; REBUILD usage/status accounting; atomic parent+session guard; preserve ordered cursors. | TestEinohandDelegationThreads |
| `messages`, `timeline_events` | `shards/engine/store/store.go:88–106,118–127,326`; `events.go:26–42`; `shards/engine/eino/runsetup.go:147–164`, `runhelpers.go:98–124` | IMPORT append-only rows; REBUILD assistant intent, tool identity/join, terminal/user rows, visible payload. Canonical and rendered tool arguments are distinct. | TestEinohandDurableEvents, TestEinohandProductContract |
| `compactions`; **new** context-view revisions | `shards/engine/store/store.go:20–21,107–117,309`; `shards/engine/eino/mw_compaction.go:72–128` | IMPORT schema idiom and compaction audit; REBUILD versioned view, atomically commit audit + accepted change, no synthetic summary message. | TestEinohandContextView |
| Posts/follows/feed guard; intent, settings, catalog, locality | `shards/engine/store/session_state_write.go:56,129–166,215`; `approved_view_verifier.go:30–55`; `research_intent.go:82`; `store.go:128–132`; `daemon/boot/catalog.go:17` | IMPORT owning services; existing ownership/deletion/locality; original intent retained as intake, not evidence certification. Fail closed on evidence references without an approved view. | TestEinohandSessionState, TestEinohandSelection |
| Exact replay/control/source-reuse, MCP and ward receipts, admitted delegation manifests/views, synthesis retry audit | `shards/engine/eino/history_policy.go`, `history_mcp_recipients.go`, `delegation_handoff.go`, `handoff_round.go`; `daemon/boot/session_eviction.go:123–162` | DROP writes/reads for these eino-only guarantees; do not remove tables, migrate history or expose an approvalless equivalent. Shared deletion/export must still handle both engines. | TestEinohandContextView, TestEinohandProductContract |

| Config input | Reference | einohand | Proof |
|---|---|---|---|
| `engine`; `engine_loop` | `shards/engine/config/config.go:20–21,282–293`, `defaults.go:30` | REBUILD strict selector using existing key; IMPORT existing default `eino`; `engine_loop` validated for compatibility but selectors never cross, explicit legacy rejected with einohand. | TestEinohandSelection |
| `delegation.max_depth`, `delegation.max_parallel_children`; agent frontmatter `model`, `tools`, `description`, `max_depth`, `require_tool_use`, `required_tool_groups`, `max_output_tokens`, `reasoning_effort` | `shards/engine/config/config.go:301–313`; `shards/engine/registry/agents.go:15–46`; `shards/engine/eino/runinput.go`, `runhelpers.go:174–243` | IMPORT agent/system prompt selection, validated limits and overrides; REBUILD admission/parallel limits. Keep current-run required-group checks without certifying evidence. | TestEinohandDelegationThreads, TestEinohandEngineSeam |
| `execution.{goal_timeout_ms,child_timeout_ms,model_timeout_ms,slow_observation_ms,retrieval_timeout_ms,retrieval_attempts_per_host,max_model_calls}` | `shards/engine/config/execution.go:9–32` | IMPORT request/deadlines/limits and applicable retrieval budgets; preserve unset model timeout, no deadline inferred from the notification clock. | TestEinohandEngineSeam |
| `providers`, `model_catalog`, `wards.vault_root`, `alaya` | `shards/engine/config/config.go:24–32,79–81,135`; `daemon/boot/boot.go:284–312,336–342` | IMPORT existing routing, qualification, keyring, user-chosen vault/local-only, index; no new URLs/keys. | TestEinohandSelection, TestEinohandWardIntegration |
| `system_prompt.{role,soul,os,tools,custom}`, `intent_analysis.{enabled,model}`, `skills.injection` | `shards/engine/config/config.go:42–60`, `context_budget.go:17–24,38–45`; `daemon/boot/intentwiring.go:59–68` | IMPORT prompt surfaces and existing progressive/bodies choice (§5); no new prompt assets. Shared server/lean-chat config unaffected. | TestEinohandSkillDiscovery, TestEinohandSelection |
| `compaction.{max_context_tokens,reserve_output_tokens,summarizer,tool_result_cap}` | `shards/engine/config/compaction_deprecated.go:8–17`; `daemon/boot/boot.go:312–328` | IMPORT resolved context window; legacy knobs remain parseable, einohand neither runs a summarizer nor revives deprecated caps. | TestEinohandContextView |

| Client dependency | Reference | einohand | Proof |
|---|---|---|---|
| SSE live/replay identity, attribution, cursors, frames | `contracts/openapi.yaml:4254–4322`; `daemon/server/events_handlers.go:74`; `sse_events.go:18–47,64–102,124–169` (same dir) | IMPORT existing schema; REBUILD safe transport projection where missing (§9). | TestEinohandProductContract |
| Tool activity and human label | `agent-jk/ui/src/shared/sse/timeline.svelte.ts:174–219`; `agent-jk/ui/src/features/chat-stream/live-activity.ts:69–75,103–107` | IMPORT name→verb and card, read existing payload for identity and `text` for label; legacy fallback unchanged. | TestEinohandProductContract |
| Root/child transcript grouping, context panel, cursor-based paging | `agent-jk/ui/src/features/chat-stream/Chat.svelte:231–252`; `agent-jk/ui/src/app/ContextPanel.svelte:74–98,243–267`; `daemon/server/chat_handlers.go:410–434` | IMPORT execution IDs and lifecycle; REBUILD sanitized calling projection for existing grouping (canonical bash vs inner name). | TestEinohandProductContract |
| Plan/progress/analysis/ward cards, busy state, steering, Continue, synthesis retry | `contracts/openapi.yaml:2079–2106,4306–4322`; `daemon/boot/researchpath.go:24–48`; `shards/engine/intent/wrapper.go:455–475`; `daemon/server/continue_handlers.go:27–36`, `synthesis.go:23–26` | IMPORT existing cards and steering; preserve current unbound extender's 409, not a new iteration extension. Synthesis retry returns documented unavailable for einohand rather than faking exact evidence. | TestEinohandProductContract |

**OpenSpec edits.** Add `einohand-engine` with all above acceptance semantics. Keep shared `agent-engine` store/loop bounds/tool-provider/registry/cancel/events/threads, usage/reasoning, nudge, hooks, budget and cancellation/typed overflow (`openspec/specs/agent-engine/spec.md:9–107,121–130,156–239,314–332`). Scope ADK-specific spine, automatic reclaim/approved rereads/summary/history and evidence/synthesis retry to `eino`; replace for einohand with §§4–7 (`:138–155,239–313,325–366`). Keep `engine-delegation` frontmatter, grants/role exclusion, attribution, scope, nudge, stop hook, steering and honest outcomes (`openspec/specs/engine-delegation/spec.md:11–129,165–175,191–214`); scope ADK, receipts, exact range reads and their size behavior to `eino` (`:130–164,176–190,215–221`). Scope `delegation-handoff` to eino (`openspec/specs/delegation-handoff/spec.md:9–43`). Keep `hooks`, `ward-hosting`, `eventbus`, `composition-root`, `shard-engine` (`openspec/specs/{hooks,ward-hosting,eventbus,composition-root,shard-engine}/spec.md:9–44,13–107,9–75,9–92,10–68`, respectively); bounded child structural requests still fold back, without handoff admission. Keep `session-state` ownership, curation, visibility, attribution and deletion (`openspec/specs/session-state/spec.md:9–111`); scope positive evidence-ref/excerpt examples to existing approved-view sources, not einohand v1. `config-plane` adds strict selector and makes loop policy engine-specific (`openspec/specs/config-plane/spec.md:97–115,217–235`). No `system-prompt` delta.

## 4. One `bash`, mediated `karta`

FreeHand's `_tool_specs` defines `command` (required) and `timeout_s` (optional), and `tool_specs` then adds a REQUIRED `description` (`FreeHand/src/freehand/runtime/agent.py:273–296`). Karta follows U2 exactly: `bash` only, object with required nonblank string `command`, required nonblank one-line string `description` (up to 160 characters), optional integer `timeout_s`, `additionalProperties: false`. Advertise `karta help`, safe examples, active-ward requirement and stale prompt aliases in the tool description. No skill middleware, deferred schemas or placeholder schema. Stay with **`karta`**: it matches product vocabulary and U3, while `zbot` is a documented CLI, not a model feature. `karta` is reserved at this one interception point only; do not install a shim or use PATH to authorize a call.

Trim leading whitespace, then detect an unquoted, unescaped literal first command word `karta` (end, whitespace or shell control delimiter constitutes its boundary). Once classified, invalid syntax is a mediated refusal, never fallback. `karta; date` refuses; `ls | karta …`, `sudo karta …`, `$(karta …)`, quoted/escaped `karta`, and `kartax` are real shell territory, not mediated anywhere later. Parse once: fixed words/name atoms or single/double quoted literal words, no expansion, pipes or redirects; one terminal `--json` followed by exactly one bounded JSON object (data, no evaluation), or `--` followed by literal delegation task text. Shell metacharacters in data are inert. Unknown/options/extra tokens, malformed JSON, bad label/timeout and unsupported reserved async verbs refuse without side effects. Cap command at 16 KiB and ordinary mediated results at 48 KiB plus a truncation marker; shell and delegation use their separate caps. Bound errors, and redact diagnostics rather than reflect arbitrary raw command.

| Verb | Inner name and backing |
|---|---|
| `help [group]` | New `karta_help`; bounded summary of capabilities actually permitted in the captured run inventory. |
| `ward use NAME`, `ward create --json …` | `ward_use`, `ward_create`; root mount/transition policy (`agent-jk/wardtools/tools.go:29,72`; `shards/engine/eino/wardtools_bridge.go:44–62`). Discover a ward via today's intent recommendation; don't add the chat-only vault roster to research (`zh/domain/ward.go:102–105`). |
| `file read/write/list --json …` | `read` / `write` / `ward_list` (`agent-jk/wardtools/files.go:30,39,48`); scoped ward capabilities, not replacements using OS paths. |
| `skill search QUERY`, `skill show NAME` | `karta_skill` (existing policy identity; `shards/engine/eino/roster_tools.go:17`); use §5, not the old middleware. |
| `memory remember/recall/revise/history --json …`, `knowledge connect/find-entities/about/schema --json …` | The corresponding exact `memory_*` and `knowledge_*` names in `shards/memory/alaya/tools.go:12–21` (not shell subprocesses). |
| `mcp list [SERVER]`, `mcp describe EXTERNAL`, `mcp call EXTERNAL --json …` | New `karta_mcp_discovery` for filtered bounded catalog/schema; invoke existing external tool name unchanged (not a guessed `mcp__` spelling; `shards/tools/mcp/executor.go:284–299,331,384,457–472`). Live provider/visibility check at execution. |
| `delegate AGENT -- TASK` | `delegate_agent` for dispatch; validate target and apply the target-specific existing `delegate_<agent>` hook/allowlist identity where configured (see §7). No `run/status/wait/cancel/read` API. |
| `session post/repost/read-feed/grant-follow/pin/close --json …` | `karta_post`, `karta_repost`, `karta_read_feed`, `karta_grant_follow`, `karta_pin`, `karta_close` (`shards/engine/eino/session_state_tools.go:16–25`, `contextbudget.go:60`). |
| `plan step/update --json …`; `context list`, `context prune --json …` | `karta_plan_step`, `karta_plan_update` (`shards/engine/eino/goal_plan.go:287–294`); new `karta_context_list`, `karta_context_prune`; bounded ID metadata or a staged view, not source retrieval. |
| Non-mediated command | Ward plane's `shell` inner identity (`zh/domain/ward.go:99–110`, `agent-jk/wardtools/shell.go:48–62`), intersection of current allowlist and active ward; no permission derived from outer `bash`. |

Hooks and authorization run once on parsed inner identity, before side effects; `domain.Result` stays typed through post hook (`zh/domain/tool.go:48–49`, `shards/engine/eino/hooks.go:208–240`). Preserve `AfterApproval` and delegation metadata for admitted folds; never cross the model boundary with a callback. Stable **new model-result codes**: `invalid_input`, `not_available`, `denied`, `ward_required`, `timeout`, `cancelled`, `exit_nonzero`, `tool_failed`; bounded text/metadata, no errors containing raw arguments, success retains existing inner results. Rejected attempts without a resolved inner name use `bash`; denial returns a useful next action (`karta ward use NAME` when no ward) without enumerating forbidden tools.

Translate absent `timeout_s` to ward default 120 seconds; reject values outside 1–300 before duration conversion, then clamp by inherited deadlines; for mediated calls apply the same optional per-call deadline, never extending a smaller owner limit. Reuse ward cwd/env, combined 8 MiB capture, 50 KB/2,000 lines/2,000 chars per line preview and `data/shell/` artifact only when shortened (`agent-jk/wardtools/shell.go:20–62,90–163`). The file is full **captured** output, not bytes past 8 MiB; preserve truncation/error markers. Strip the existing `$ <command>` echo for einohand; raw shell stdout can itself echo the command, so Timeline contains only label and safe status, not stdout or artifact filename derived from command. Keep result/artifact local under existing policy.

**Reject detached jobs**: no persistence/registry and no instructions to use `nohup … &`. Use the ward plane's per-command process group; it currently kills on context cancellation, not on successful leader exit (`agent-jk/wardtools/shell.go:130–139`, `shell_unix.go:15–32`). Add a small typed bounded-run interface on the existing `WardTools.Shell` value (not another model tool); legacy `Exec` retains its output, while the bounded path returns typed exit/timeout/cancel and never includes the legacy command echo. Cleanup covers success, timeout, cancel and graceful daemon shutdown without signaling a recycled group ID; test redirected descendants and abandoned pipes. Fail closed where that seam or equivalent cleanup is absent. This is not a sandbox: adversarial new sessions/process-group escapes, absolute paths, network and direct CLI/loopback are not contained; no claim of no-bypass for ward authority. No workdir outside wards: named follow-up **Unhosted workdir and authority**.

## 5. Skills for 1,000

(a) Extend `resourceindex`'s existing bounded search with a skill-kind filter for command discovery; it stores reserved alaya kinds, and mixed `Relevant(ctx, goal, 12)` cannot guarantee 12 skill matches (`shards/engine/resourceindex/resourceindex.go:29–32,245–267`, `daemon/boot/intentwiring.go:196–210`). For `search`, default fixed top 8, filter to allowed registry members (and provisioned subset when set), then deterministically order relevant hits and fill any shortfall with lexical matches. `show` is exact registry lookup of an allowed name, not a semantic/ranked body lookup or network fetch (`shards/engine/registry/skills.go:33–45,65–105`); cap response and report truncation. No 1,000-line help/list, no reliance on unscoped index hit as authority.

(b) Today's analyzer gets the whole registry internally, sorted by recall then name, capped to **20 rendered candidates**; prompt asks for names from that set, validation checks membership, wrapper drops unknown skill names and `SkillsProgressive` sorts survivors alphabetically, not by score (`shards/engine/intent/packetbuild.go:20–70`, `packet.go:15,122–149,163–177`, `default_prompt.md:8,42`, `wrapper_prompt.go:51–89`, `shards/engine/sysprompt/sysprompt.go:193–204`). No separate count/dedup guarantee on recommendations there. For einohand feed a bounded explicit ranked skill candidate slice into the existing packet build, and normalize validated recommendations at analyzer data boundary (dedup, at most 8, budget below); leave `Wrapper.RunGoal` and rendering untouched. Analysis disabled/no match means no recommendations/section, not a larger listing; `karta skill search` still works.

(c) Current fallback is **already** 20 alphabetical skills, not 1,000 emitted. Replace the *ranking* for einohand when the skill index is cold/off/error/zero-hit: lexical lowercase word matches over name+description, exact name highest, then name tokens, then description; stable name tie-break, omit zero matches. Use shared scorer for intent and commands; bounded heap/top-k or sort then slice (only prompt/output size must be bounded). Treat index gaps after edits as lexical until semantic data catches up; do not drop known-good semantic order in the mixed packet for other resource types.

(d) Reuse coalesced boot/registry subscriber and `Indexer.Sync`; bound the worker to daemon context and retain current probed MCP indexing; latest snapshot wins (`daemon/boot/boot.go:336–342,453–473`, `shards/engine/resourceindex/resourceindex.go:99–159,185`). Skill bodies always read from live/scoped registry, so stale semantic rows cannot resurrect removed skills.

(e) `TestEinohandSkillDiscovery`: register 1,000 synthetic skills, put true matches near the alphabetical tail, fake semantic ranks (including stale/duplicate hits), disable embeddings/index and assert the same relevant family wins lexically; prove both actual analyzer packet and goal prompt bounds, on-demand show, hot-add/removal, whitelist and no second schema.

(f) Budget **additional rendered skill material ≤512 estimated input tokens and ≤1,536 UTF-8 bytes**, at most eight unique IDs; count both Task Analysis mentions and `## Skills`, including headings/suffix; analyzer packet skill material ≤1,024 estimated tokens (trim descriptions and stop before cap). Filter complete recommendations upstream against existing render cost; if `skills.injection: bodies`, charge each unchanged full body and omit any that cannot fit (show remains available); no prompt rewrite. This estimate is not provider tokenizer authority; the independent final request guard still applies. `SkillsProgressive` and progressive Task Analysis still say `karta_skill` (`sysprompt.go:166–169,197–203`); the bash description names the mapping to `karta skill show`, not a rewrite of system text.

## 6. Context view and budget

Use an additive migration (`SchemaVersion` 29 → 30, or next free version at landing) with append-only revisions keyed to session and **root/view scope**; CAS previous revision, ordered stable message IDs, operation, boundary and audit timestamp. Root and child views never edit each other. Persist scope and engine of origin at execution creation, not inferred from today's config (legacy rows default to legacy projection). Rows/execution IDs are authoritative; provider messages are copies. Persist canonical tool intent with a safe call descriptor before dispatch and tool output before its event; do not redo a tool to fill in a missing result. View revisions store IDs, not a second transcript. Delete view data with owned session/ward.

Prune a complete finished exchange (assistant tool-call batch and all matching results, plus linked trimmed model-only output), never an orphan role or a partial parallel batch. List only model-visible candidate refs/sizes; protect the current goal, instructions, newest user turn/current batch, active child/plan signals, and policy-bearing rows. Historical sensitive tool outputs are not read back across attempts; preserve safe structural pairing or omit entire exchange. `PreCompact` must allow before staging, and report accepted/rejected/reverted compaction through existing stats; no new kind. This is prune-only, not evidence replacement or a summarizer endorsement.

Apply staging to a copy immediately before the serialized request check including bound tool info (`shards/engine/eino/request_budget.go:16–53`); IMPORT `compaction.CheckRequest` (`shards/engine/compaction/request_budget.go:14`), no provider call on local overflow. Accept only a successful, complete structurally valid provider response, atomically commit the accepted view/audit before processing its new calls or final answer. On defined rejection discard staging and retry the previous accepted projection at most once (only if it fits and deadline/call allowance still permits); no retry after side effects, late/cancelled stream or ambiguous acceptance. Both attempts count against caps; otherwise emit typed overflow/failure. Commit failure is terminal before effects. Reopen DB and reconstruct the accepted structural projection for the next same-session goal request; a rejected revision never becomes active. The actual waiting-run `Resume` remains unsupported as in the reference, no invented API or crash-replay of tools. Test provider message order/IDs, original row hashes, conflict/rejection, crash before/after commit and no re-execution.

## 7. Synchronous delegation threads

Resolve the target from the captured registry, exclude system-role/unknown/ungranted agents, clamp grant against owner depth, apply model/local-only routing and inherit cancellation and ward plane without granting child ward use/create. Normalize policy identity using the reference dispatch name and target-specific `delegate_<agent>` lookup (`shards/engine/eino/delegation.go:85,108–132,177–276`; `runhelpers.go:231–251` in that dir). Use the resolved target identity for hook/ledger consistently (accept legacy dispatch policy alias only deliberately and test precedence; a specific deny cannot be bypassed). Validate before allocating a child. Append the guarded child row (`shards/engine/store/guarded_child_execution.go:6–42`) before `started` — failure creates neither an orphan nor a start event.

Before the round enters any execution, parse/classify the whole batch once; consecutive valid child-only groups may run up to `max_parallel_children`; any other call (especially ward/feed mutations) is an ordering barrier. Preserve input-result ordering by call ID despite completion order, never enter the gate again via the dispatcher. Durably queue/dequeue only real waits; join admitted children on cancel, terminalize queued refusals without running them. No implicit detached lifecycle or receipt-based handoff. One bounded fold-back (proposed cap 8 KiB of UTF-8 answer with explicit truncation) returns outcome/child ID/useful answer or honest failure/empty status. Required tool groups count only current-run permitted successful inner calls; a model saying it did the work is not enough. `SubagentStop` advisory, parent `PostToolUse` still gates visibility (`shards/engine/eino/delegation.go:276–354,367–381`); child findings aren't evidence certification; plan state updates reflect actual outcomes only. Existing private/shared feeds retain ownership, follow gates and staged promotions independent of handoffs. The reference excerpt verifier joins `delegation_result_views` (`shards/engine/store/approved_view_verifier.go:34–55`); do not turn off validation or certify fold-back text to satisfy it. einohand v1 supports claim-only findings, refusing evidence refs/excerpts without an admitted view; no on-disk feed export (`daemon/boot/session_state_wiring.go:19–32`).

## 8. Mounting (superseded by amendment v3 §8 above)

The original text — a runtime `engine:` selector and a rule-5.1 amendment — is struck: the
owner chose build-time selection, and 18 made the rule about engines. See §0b.

## 9. Conformance and UI

`WithToolRoster` places a marker after static Tools; the run replaces it via `domain.WithRoster` using a **single bash def**, not the inner inventory (`shards/engine/sysprompt/sysprompt.go:76–85,110–118`, `zh/domain/capability.go:332–340`, `shards/engine/eino/runhelpers.go:257–260`). The composed result still includes `## delegate_agent` and FAILED-handoff advice in seeded Tools (`shards/engine/config/seedassets/prompts/tools.md:1–15,40`), plus progressive skill wording above and the wrapper ward instruction (`shards/engine/intent/wrapper_prompt.go:36–49`). Accept stale text in v1 **only** with explicit replacement mapping on bash/help, no shipped persona edits, and S2 success. The actual offered roster wins. Do not offer aliases as extra schemas.

Existing wire types suffice, but existing SSE does **not** forward `ToolCallPayload` nor does the browser read it (`daemon/server/sse_events.go:18–47,64–102,163`, `events_handlers.go:74`; `agent-jk/ui/src/shared/sse/timeline.svelte.ts:174–208`). Use already-declared `tool_call` (`contracts/openapi.yaml:4281–4293,4582–4601`) for sanitized inner `tool` and existing `text` for the label. Document field semantics contract-first and run codegen; add no field, kind or endpoint. Carry both in live and durable replay. Make the narrow client decode/render change; older frames keep their fallback. Chat transcript currently forwards `ToolCalls` unfiltered (`daemon/server/chat_handlers.go:410–434`): project einohand calls/results by persisted origin to label plus safe typed metadata, preserving IDs and resolved delegation name where the existing tracker expects it. Use a neutral label if the model echoes the command in `description`; do not mirror raw arguments, stderr, host paths or capture into Timeline-facing tool records. Canonical raw data stays store-side; this is a rule for automatic tool details, not a ban on people discussing commands in prose. Test a unique secret marker through malformed, successful and cancelled calls, DB replay and transcript paging. Existing UI components/layout remain.

Run the real binary driver under the current product fixture with both selectors in isolated homes (`daemon/apiconformance/daemon.go:51–56,74–118,187–197`, `scenarios_test.go:85–106`, `contracts/conformance-scenarios.json:5–255`). Keep all current scenarios on the same manifest and asserted expectations, including wards/no-vault distinction, provider failure and SSE. Extend with a deterministic fake provider research path (current manifest does **not** prove one-schema successful research or inner MCP dispatch): assert analysis → named tool label → child start/finish → final outcome, refresh/reconnect parity and no raw command in generated-client transcript; cover unsupported exact-retry guarantees without falsely marking them successful. Run existing UI unit/E2E plus a research timeline regression; no client fork. Ordinary chat, model catalog, wards and exported session metadata remain available.

## 10. Sequence and acceptance

Each task below is one green commit, not a PR that flips production defaults. Write/plant the named test against `8b413a5` before its implementation; record no matching PASS in the main worktree (missing new test/package alone is not adequate evidence: transplant an external failing fixture/probe or demonstrate the behavioral plant at the first compiling seam). Record both output and failure reason. Replant independently after implementation, restore, rerun and record PASS. Future commands below are instructions for implementers, **not run in this read-only plan**.

Define shell helper from repo root once (each argument is one required top-level test):

```sh
pass() (
  dir=$1; pkg=$2; shift 2
  pat=$(printf '%s|' "$@"); pat=${pat%|}
  cd "$dir" || exit 1
  output=$(GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v -run "^($pat)$" "$pkg" 2>&1 || :)
  if printf '%s\n' "$output" | grep -Eq '^--- FAIL:|^panic:|^FAIL([[:space:]]|$)'; then
    printf '%s\n' "$output"; exit 1
  fi
  for name in "$@"; do
    printf '%s\n' "$output" | grep -E "^--- PASS: ${name} \\(" || exit 1
  done
)
```

| Change / tasks (measure → planted falsification) | Acceptance commands (≤5 each) |
|---|---|
| **19 — independent seam (S1).** 19.1 the package under `engines/einohand` (its own module; `ENFORCED_ENGINES` gains it; its `AGENTS.md`), the `bash` schema, a fake Eino round, lifecycle/steering/limits → mount a second schema or let one excess model call through. 19.2 persisted-first bus/linkage/usage → publish before append or swap row ID. 19.3 parse once + inner hooks/typed approvals/allowlists → route invalid leading `karta` to shell or apply hooks under `bash`, run a denied approval. 19.4 the engine-contract suite (amendment 9) → a frame the suite checks, dropped. | `pass engines/einohand . TestEinohandEngineSeam TestEinohandDurableEvents` <br> `pass shards/engine ./einohand TestEinohandCommandRouting TestEinohandInnerPolicy` <br> `pass shards/engine ./einohand TestEinohandContractSuite` |
| **20 — hosted shell and ranked discovery.** 20.1 map ward plane and timeout/capture → execute outside ward or overflow deadline. 20.2 real product shell parity and lifecycle → leave redirected background child alive after leader exit. 20.3 raise `skillCapacity` 256 → 2,048 (amendment 2), then rank/cap and hot sync with 1,000 fixture skills → remove lexical rank, use a stale entry, or append a 21st skill; assert packet/goal prompt render through actual selectors. | `pass shards/engine ./einohand TestEinohandWardShell TestEinohandSkillDiscovery` <br> `pass agent-jk ./wardtools TestEinohandWardIntegration` <br> `pass shards/engine ./registry TestSkillCapacityLoadsOneThousand` (bound 2,048) |
| **21 — view (S3).** 21.1 migration, persisted engine origin/safe call descriptors, view ownership CAS → misclassify old rows or permit two winners/cross-session revision. 21.2 complete exchange staging, budget, audited accepted/reverted/reopened view → commit before provider acceptance or re-run a call after cancellation. | `pass shards/engine ./store TestEinohandContextViewMigration` <br> `pass shards/engine ./einohand TestEinohandContextView` |
| **22 — threads and feeds.** 22.1 child row/limits/attribution/cancellation + plan lifecycles → allow system role/wrong-parent child or schedule a ward write through a parallel group. 22.2 post/read/share/repost policy and attribution → publish body or commit PostToolUse-denied repost. | `pass shards/engine ./einohand TestEinohandDelegationThreads TestEinohandSessionState` |
| **23 — the build-time product (S2 before promotion).** 23.1 the two tagged wiring files, `build:agent-jk-hand` + the headless twin, `verify`/lint/gates over both builds, the scoping deltas → eino code reachable under `-tags einohand` (or the reverse). 23.2 contract-SSE/TL projection + the named UI dependencies (amendment 3: the context meter's line formats, the `session` terminal text, `steps.ts`'s `bash` card showing the command per amendment 10, `LiveNarration`'s label) + generated-client real-binary dual fixtures and UI regression → drop `tool_call.tool` from replay, expose a marker from history, or break the meter's `THINK_RE`. 23.3 release evidence, main-fail ledger + scorecard → disable one scenario or use eino instead of requested fixture selector, assert the harness catches it. | `pass daemon ./boot TestEinohandSelection` <br> `ZBOT_CONFORMANCE=1 ZBOT_CONFORMANCE_TARGET=product pass daemon ./apiconformance TestEinohandProductContract` |

Do not promote without relevant `task test:zh`, `test:shards`, `test:daemon`, product/daemon builds, both `test:conformance` targets, UI checks, `task gates`, lint, hygiene and `task verify`; independent reviewer, no P0/P1. Gate imports/build in standalone `GOWORK=off` and confirm `task codegen` produces no unexpected generated drift after the contract-first transport change. No live network calls in acceptance tests. Product fixture should build a fresh embedded product; verify explicit selected-engine behavior, not merely that health answers.

## 11. Risks and kill numbers

- **S1 (one day, deterministic provider):** Zero tolerable wrong inner identities, denied mutations, lost typed approvals, orphan rows or live/replay mismatches. Exactly one tool schema on every root/child attempt, including fallback/nudge. Any violation kills the driver seam until corrected; no second schema or adapter fallback as workaround.
- **S2 (five tasks × three trials on each engine, same model, persona, home/tool fixture):** skill load, MCP schema/call, ward read, delegate/post, prune/continue. Measure calls to first useful action, task success, bytes and latency with comparable workloads. Kill for median >2 extra calls or >10 percentage points lower success; any one-tool/privacy failure independent of success. Report request-byte delta, not the superseded “≤60%” pinned-prompt target (U5 keeps today's prompt). Use explicit owner-authorized non-fixture trials only; no external calls in verification tests.
- **S3 (one day each, view and process):** Zero re-executed calls, revived pruned spans in the same scope, projection mismatches after reopen, or provider calls past budget. Zero surviving in-group descendants on complete/cancel/timeout/graceful exit on each supported shell platform. One miss blocks that feature/platform. No claim on escaped process sessions or containment of path/network/loopback in a trusted ward.
- Greatest integration risk: preserving inner identity and child grouping while **never** rendering raw commands, on both live SSE and durable paging. Greatest model risk: unchanged guidance names unavailable schemas. Kill tests exercise both, rather than hiding prompt drift by adding aliases.

## 12. Owner questions and defaults

1. Keep reserved spelling `karta` despite desktop name? **Yes**, mediate only literal leading token; document collisions instead of installing any CLI shim.
2. Accept stale seeded/dynamic prompts for this opt-in v1? **Yes only if S2 passes**, keep tool description mappings; a failing trial is an owner decision, not license to redesign prompts.
3. Need resumable waiting runs, durable detached shell, or an unhosted workdir? **No for v1**; follow-up goals reconstruct views; no new process or shell authority. Consider unhosted authority separately.
4. Need evidence-linked feed excerpts in einohand v1? **No**; keep ordinary findings and fail closed rather than reintroduce admitted evidence under another name.
5. Should rollout change seeded default or inherit historical sources? **No**; explicit selection, existing sessions remain readable, fresh authorized research for new work, exact history/evidence workflows remain in eino. Reserve async grammar without exposing it in help as implemented.
6. **The registry's skill bound** (amendment 2) — **DECIDED 2026-12-07: 2,048** (room to grow; the Settings skill list needs paging beyond a few hundred either way).
7. **Transparency** (amendment 10) — **DECIDED 2026-12-07: show the real command** — `description` labels everywhere live; the command and its bounded output stay visible to the person in the tool card, as `shell` is today.
8. **First runnable build** — **DECIDED 2026-12-07: selectable in 22**, after four changes built in the dark (the "no mishaps" order); no early mount.
