# Session Handoff — Karta, 2026-12-01 — CONTEXT COMPACTION + SHARED SESSION STATE (implemented, verified, reviewed; uncommitted); five OpenSpec changes open in one tree
> Written after the session that implemented `shared-session-state` and
> `retain-session-history-through-compaction` end to end, on top of the
> four earlier uncommitted changes (`delete-ward-sessions`,
> `memory-workspace`, `bound-delegation-context`, `structured-delegation-
> handoff`) and `recover-research-synthesis` (partly implemented). Nothing
> is committed; nothing is pushed. The dev stack is RUNNING (daemon
> `0.0.0.0:8787` via air, Vite `0.0.0.0:9245`). Delete after reading.

## 0. What this session built (read this first)

**The failure it fixes.** Research runs died on the local input guard
(`model input budget exceeded … 119808`) after 32/37/18 tool calls. Root
causes found and fixed: the compaction trigger and the send guard measured
*different payloads* (messages-only bytes/4 vs messages+tools bytes/3), so
compaction was starved; summaries were adopted unconditionally as system
messages; nothing could reopen an exact result after compaction.

**Two OpenSpec changes, both implemented and reviewed (xhigh, two rounds):**

- `openspec/changes/shared-session-state/` — append-only post store
  (`posts`, `follows`, schema v2) behind `domain.SessionState` (swappable;
  SQLite today). Every agent writes only its own feed; reads by follow
  (non-transitive, session-lived); `shared` takes only reposts by the
  source author or orchestrator; orchestrator follows all and pins/closes.
  Tools `karta_post/karta_repost/karta_read_feed/karta_grant_follow`
  (+`karta_pin/karta_close`, orchestrator). Contract **0.9.0**: five event
  kinds + `SessionStatePayload` (metadata only, never a body), codegen zero
  drift, `frontend/src/shared/sse/timeline.svelte.ts` subscribes to them.
  **No on-disk feed export** (review P0: ward shell is unsandboxed) —
  feeds reach users via Timeline/SSE only.
- `openspec/changes/retain-session-history-through-compaction/` —
  `reclaimMW` replaces `compactionMW`, ordered AFTER `budgetMW` (sees final
  tools + nudge) and BEFORE `usageMW`'s guard, measuring the SAME composed
  payload the guard does (`composedEstimate`). Target in guard units,
  clamped below the limit (`reclaimTarget`). One bounded summary via
  `compaction.Service.CompactCapped`: capped `SummarizeCapped` with stop
  reason (truncated/unknown/empty → `ErrSummaryRejected`); **fidelity pass**
  strips every literal absent from the approved input; protected spans
  named explicitly (instructions, ORIGINAL task, CURRENT task, newest
  complete exchange — never summarized); summary inserted as an
  **assistant-role** historical block; **candidate measured before
  adoption** (an over-limit candidate is discarded, history untouched).
  Nudge tracked by identity, not index. `compaction.md` seeded once
  (operator's format) under non-editable host rules. `get_message_by_id`:
  approved projections saved after `PostToolUse` for every ordinary result;
  reads scoped to own execution (+ approved cross-exec projections for the
  orchestrator; system rows denied; UTF-8-safe 4 KiB pages; counterpart ID).
  Follow-up turns re-seed approved projections only (no durable marker
  needed — gate test proves it). `findings.md` records task 3.3.

**Evidence.** `TestADKReclaimSurvivesLongResearchChild`: 32-round child
reclaims mid-run (est ~2600→~1070 vs 2600), completes, every tool runs
exactly once, exact task verbatim, all three conflicting figures reported.
`TestFollowUpTurnHydratesApprovedHistoryWithinBudget`. Task 3.3 (two
models, 3 seeds): summary alone recovers **0/6** omitted facts; summary +
`get_message_by_id` opens the exact cited IDs **6/6, zero wrong IDs**, and
recovers revised figure, independent estimate and exact constraint —
**GLM‑5.3 Flash, untrained, follows a reference when told to reopen it.**

**Verification (all after the final edit).** `CONTRACT_CHANGE=1 task verify`
→ exit 0: gates OK, lint 0, budget 30.1 s/32, conformance `-race` OK,
svelte-check 0 errors, build OK, **211 Playwright**. Log
`/tmp/karta-final-verify.log`. Smoke: healthz OK, 34 models,
`~/.zbot/config/prompts/compaction.md` seeded.

**Known limits (honest).** (1) The summarizer in the engine acceptance
test is a fake; 3.3 is the real-model evidence, run as a tool probe, not
through the live ADK loop. (2) `recover-research-synthesis` 2.2 (contract-
first synthesis-only retry + UI) is NOT implemented; its 2.1 overflow
outcome is covered by the reclaim pass's typed skip. (3)
`structured-delegation-handoff` shrink to "reposted + unresolved"
(`shared-session-state` 3.1) is deferred with that change. (4) Rows that
predate approved projections read as "[Historical result omitted…]" on
re-seed — never a leak, a loss of convenience only. (5) Uncapped
third-party summarizers adopt as `summarize-uncapped` (weaker gate, shown
on the Timeline); production uses the capped path. (6) Feed paging cursor
is feed-scoped and pin-aware; export removed.

**Review record.** Two xhigh rounds on the plans (14 + 3 findings fixed),
one xhigh round on the code (compaction: 9 findings, all fixed; state: 1
P0 + 5 P1 + 2 P2, all fixed). Specs updated where a fix changed a promise
(config-plane export → SSE-only). All five open changes strict-validate
with zero cross-change MODIFIED conflicts.

**Next (operator's word):** commit per change with explicit staging (the
tree interleaves five changes — stage by file list, never `git add -A`);
then `recover-research-synthesis` 2.2; then the handoff shrink; then
archive. Do not rerun India until the operator asks.

---

# (Previous record, 2026-11-30) — EDGES YOU CAN TRUST (distill-relations shipped after G1/G1b/G2/G2b/G2c/G2d; before it memory you could see, the ontology as data; the capability is Alaya, semantic recall is on); the queue is empty; next change on the operator's word

> Written at the end of the session that shipped `distill-relations`
> (operator: "start on distill relations" — the third and last slice of the
> memory-layer plan), after `memory-browse`, `knowledge-ontology`,
> `memory-recall-embeddings`, the two renames (Chitta → Khosha → Alaya), the
> TUI and the three parity changes. Delete after reading. Decision records:
> `docs/architecture/run-quality-research.md` (§8),
> `docs/architecture/intent-analysis-enhancement-plan.md` (S1 done, S2–S4
> open), `run-legibility-plan.md` (shipped),
> `docs/architecture/memory-graph-ladybugdb.md`.

## 1. Where everything stands

**No active OpenSpec change. The queue is empty.** The newest archive:
`openspec/changes/archive/2026-11-29-distill-relations/` (before it:
`memory-browse`, `knowledge-ontology`, `memory-recall-embeddings`, the two
renames, `tui-observe`, the three parity changes). `origin/feature/provider-plane-and-model-catalog`
is at `0f85030` + **123 unpushed commits** (NOT pushed — the operator
pushes). The dev stack is STOPPED (verify ran with it stopped) — restart it
first (§3). `openspec validate --specs` 39/39. Budget gate **29.2–29.9 s of
32** warm — the next slice plans its shave.

**Edges you can trust** (`distill-relations`, archived; G1 10P1/2P2 + G1b
6P1/4P2, G2 7P1/5P2 + G2b 5P1/3P2 + G2c 2P1/3P2 + G2d ready). Contract
**0.6.0**: `GET /api/knowledge/relationships/{id}` — one edge with its
derived summary (`support` = distinct NON-EMPTY sessions, the `basis` mix
with `unrecorded` for a legacy edge, first/last support, `type_status` ∈
accepted | proposed | retired | unregistered), its type's definition and
its contributions — bounded, newest first, `truncated` — each with its
provenance, basis, the requested type, the asserted endpoints, the record
ids and the records (superseded = historical). Schema **v6**: a
`RelationshipContribution` ledger (derived string PK; NO secondary index
exists in the engine — a bounded scan), one unit per edge per session
(distiller) or per execution (agent), the identity checked BEFORE the
confidence converges; a call without either appends one non-deduplicated
unit and never converges; a sessionless unit is corroboration, not a
session. Relation types go through the proposal loop like entity types
(votes match name + parent + definition; the third DISTINCT session
promotes; caps shared; the crossing batch writes under the promoted key);
a pending type is usable ONLY through a valid vote in the same extraction,
written under its accepted parent with `requested_type` on the unit —
never relabelled; a refused or conflicting proposal never authorizes its
verb; a retired verb is refused by name and reaches ONE kinded correction
(drop → commits without the edge; repeat → the attempt fails by name);
`UndeclaredTypes` carries `Relations`, `AcceptedRelations` and `Retired`
separately. Endpoints resolve against a batch-local two-pass declaration
index (pass 1: normalized spellings per owner, a shared alias refuses;
pass 2: EVERY raw spelling probed against the store — the store only trims
and lowercases — any claimant that is not the declaration's own row
refuses; a declaration by id bumps that row, never a new entity; an
`ent_` miss is a dangling error; a name miss creates and is reported).
Evidence by preserved ORIGINAL slots (`slotMap` survives cap/compaction;
null / non-integer / capped / duplicate / superseded citations are
unusable — `[null]` is never slot 0); an affirmative edge needs `stated`
or `implied`; same-batch citations fold into one unit (the strongest
basis, the union of records, the pending attribution kept).
`knowledge_connect` is one transaction (both endpoints or neither;
`ConnectResult.CommittedIDs` feed the agent event — the edge and the
created endpoints, none after a failure). **No symmetry, no inverses, no
transitivity** (deferred, D-DR6). The frontend: a Relationship inspector
(chips with `aria-pressed` per edge, → / Enter / ← / Escape, the evidence
and the contributions with per-unit attribution, "Open session" for any
resolvable contribution, the registry link through an app callback;
Escape yields to an open modal; a held late answer never renders), the
dossier's edges with their summary, the Work tab's `knowledge_connect`
step (the verb, the created endpoints on the label, a refusal's accepted
list). Governance fixtures frozen first (`distiller/testdata/
relation-governance.json`, 14 cases — structural vs semantic, the evidence
compared by id against independently read records); the transactional
cases on the real driver (`ALAYA_DRIVER=ladybug`: the ledger's rollback
unfiltered — a valid edge's unit written, then the dangling edge —,
sessionless units, every raw spelling probed); the migration proven on a
clone of the operator's graph AND on a synthetic genuine-v4 fixture on
every run (no registry, no column, no ledger → the backfill, the ledger
recreated EMPTY — a zero count alone reads the same as an absent table).
**The stack's first start on the final build migrated the operator's graph
to v6** (the ledger empty until the next distillation).

**Memory you can see** (`memory-browse`, archived; G1 8P1/2P2 + G1b 2P1/4P2,
G2 8P1/3P2 + G2b 5P1/2P2 + G2c 3P1/3P2 + G2d ready). Contract **0.5.0**:
four read-only routes over Alaya — `GET /api/memory/records` (the agent's
own hybrid recall with its filters; each hit with score and lanes; top-N),
`GET /api/memory/records/{id}/history` (the revision chain both ways, bound
20, `truncated` judged at the actual ends), `GET /api/knowledge/entities`
(prefix, the coarse root — `other` included — or a precise type expanded to
descendants; or browse), `GET /api/knowledge/entities/{id}` (the depth-1
dossier; a nil or non-matching anchor is 404). The GET policy of every
other read (`memory-browse-exposed`, the operator's decision — the daemon
and the frontend run on `0.0.0.0`; the loopback-only refusal was
withdrawn); `Cache-Control: no-store` on every response; the query is
never logged; a fixed message for anything but the operator's own
validation words. Every
generated binding failure on EVERY route is a typed 400 (one
`ErrorHandlerFunc`); `400` declared on every bound operation. **The Memory
view** — a main-navigation row beside Wards: Search (what a `memory_recall`
would find, as cards with provenance — "Open session" only for a resolvable
session — confirmations, entity chips → Graph, the revision chain, filters,
the refine prompt) and Graph (browse; centred on an entity: the depth-1
neighbourhood drawn beside a keyboard-operable list, parallel verbs grouped
under one neighbour, the records referencing it, breadcrumb + back — Back at
the root returns to the listing). Honest states; the "as of" stamp moves
only for data on screen; debounced search with abort + latest-request guards
on every async path (a newer navigation aborts and invalidates a pending
lookup). In the Work tab, **"Memories returned by recall"** — per call,
strictly parsed, delegated recalls too. `alaya.BrowseRecall/BrowseHistory/
BrowseAbout` are the agent's reads minus the resource-index kinds, below
`Dispatch`; the server consumes a narrow `AlayaReader` bound in `cmd/zbotd`.
The conformance fixture seeds memory through the real distillation and
revision paths (`zbotd --seed-memory`, refusing an existing database —
current or legacy name — before anything opens or renames it); scenarios
`memory.search` and `knowledge.entities` (20 scenarios / 3 gaps). **A latent
defect fixed on the way**: the exposed-bind detector read `:8787` (every
interface) as loopback — it now fails closed (only `localhost` and a loopback
IP are loopback).

**The ontology is data** (`knowledge-ontology`, archived; six review
rounds): an `OntologyType` registry (schema v5, identity `(kind,key)`) seeded
with the seven entity roots and ten relation roots; legacy names retired,
readable, non-assignable; `Entity.type` the coarse root, `ontology_type` the
precise key; the distiller proposes ≤ 3 entity types per session (enforced
by the service), votes match name + parent + definition, promotion at the
third with the crossing batch assigning; one correction completion then a
named failure; caps visible with a sticky `accepted_limit` block; one
transaction per session under `s.mu` through the commit; contract 0.4.0
with six typed 409s; the eighth tool `knowledge_schema`; the Knowledge types
card. Rollout proven on a clone of the operator's graph (24 types = 17 roots
+ 7 legacy relation labels) and on a synthetic v4 shape; **the stack's first
start on the final build already repaired the operator's registry** (the dev
stack ran it; `/api/knowledge/types` answered 24/7/7).

**Semantic recall is ON** (`memory-recall-embeddings`): `zbot daemon setup`
provisions the ONNX runtime (NuGet) and `bge-small-en-v1.5` (Hugging Face),
digest-pinned; the daemon's gate attaches the producer only when the
pipeline is proven; health / `zbot daemon status` / Settings → Advanced show
the state with closed reason codes; three lane defects fixed — the real
model scores the paraphrase fixtures nDCG@10 0.938.

**The capability is Alaya** (`backend/alaya`, `alaya_tool_invoked`,
`alaya:`, `<data-dir>/alaya`, gates rule 5.7 keeps both retired names inside
the renames' seams). The feature deck: `docs/karta-feature-deck.html` (28
slides, every feature with an example, how and when it works).

## 2. Operator decisions (binding)

Unchanged: D-U1…U7; D-T1…T6; D-P1–P6 + the D-P1 amendment; D-R1–R7
(rail-peek);
D-C1–C6; D-L1–L8; D-M1–M6; D-G1–G6; D-N1–N6; D-W1–W6; D-K1–K8;
D-A1–A8; D-MR1–3; D-E1–8; D-O1–O12 (knowledge-ontology, with the fold-ins
the reviews forced into the design: the retryable failed-attempt marker,
`s.mu` through the commit, the omitted-entity rule, the newer-schema refusal
before ANY write read from every meta table — the highest refuses, the
SURVIVING marker selects the migration —, the id-first typed upsert,
retired-name acceptance with revalidation). **Taken as recommended this
session — D-MB1–D-MB11 (memory-browse)**: read-only; the search box is the
agent's recall; provenance is the trust surface; the graph is depth 1 and
drawn by us; "returned by recall", not "used"; no live push; top-N with no
cursors; D-MB8's loopback-only refusal WITHDRAWN by `memory-browse-exposed`
(the operator's `0.0.0.0`; reads follow the GET policy; the accepted risk
is recorded; bearer-backed LAN reads are deferred);
discovery explicit (`other` findable; a nil anchor is 404); the UI's recall
is not an agent's; generated binding failures are typed on every route.
**Settle names before renaming** — Alaya is final unless the operator writes
a decision.

**Taken as recommended — D-DR1–D-DR12 (distill-relations; its archive's
design.md numbers them D-R1–R12 — NOT rail-peek's D-R1–R7)**: relation types
via the existing proposal loop; the write gate (accepted keys/names/aliases
only, a typed refusal with the list; `ent_` miss = dangling error; a name
miss creates + is reported); pending / retired / undeclared distinct at a
kinded preflight with the drivers rechecking verbs after promotions; the
retired verb's one correction (drop → commit; repeat → fail by name); the
two-pass ambiguity-safe resolver; evidence by preserved slots (`inferred` =
a candidate); the ledger keyed edge+session / edge+execution, identity
before convergence, one transaction for Connect; **no symmetry / inverses
/ transitivity (deferred)**; contract-first bounded detail; the inspector
via app callbacks; fixtures frozen first (transactional cases on the real
driver); the migration v6 on a copy first, no fabricated evidence; the
operator's retired labels stay retired (visible, the re-accept path; no
manufactured proposals); the budget plan (baseline 29.6 s, no shave).

**Not yet decided — candidates for the NEXT change, propose on the
operator's word**: symmetric verbs (a legacy reverse edge beside a new
symmetric one is a migration question of its own); inverse mappings; a
path tool (traversal); a `zbot memory` CLI command; an Alaya SSE topic
(live memory updates); an operator edit/delete path for records and edges;
bearer-backed LAN reads (the accepted risk of `memory-browse-exposed`);
temporal validity / arbitrary edge properties.

## 3. Open items (prioritized)

0. **ARCHIVED 2026-12-02 — six OpenSpec changes, specs synced, committed.**
   `memory-workspace`, `bound-delegation-context`, `delete-ward-sessions`,
   `structured-delegation-handoff`, `retain-session-history-through-compaction`,
   `shared-session-state` → `openspec/changes/archive/2026-12-02-*`. Each met the
   project's archive rule (review task done, `task verify` green after the final
   edit). Delta specs synced into canonical `openspec/specs/` per the archive
   skill: ADDED-only deltas appended; the three MODIFIED blocks
   (`engine-delegation` ×2, `agent-engine` "The model context is budgeted") were
   diffed scenario-by-scenario first and are strict supersets (every canonical
   scenario preserved); two NEW capabilities created from ADDED-only deltas
   (`delegation-handoff` 2 reqs, `session-state` 8 reqs) with authored Purposes.
   Spec tree: `openspec validate --specs` **41 passed / 0 failed**. Strict mode
   was ALREADY failing on 23 specs at HEAD (the >500-char requirement-text
   rule, across specs nobody touched today); now 21 — the two I authored are
   strict-clean. `shared-session-state` archived with ONE deferred task (3.1,
   the feed-backed handoff transition, recorded as deferred with the handoff
   change).

   **NOT archived — `recover-research-synthesis`**: 1/7 tasks, review never
   ran, verify never ran. Its open work (synthesis-only retry 2.2, capability-
   aware child bounding 1.1) is NOT built; archiving would record unbuilt work
   as done and violates the archive rule. It stays open on purpose.

   The archive's `task verify` surfaced three real gaps (fixed in the
   preceding commit): the tokenizer cache was no longer created at boot after
   the v0.3.0 bump (a package-init side effect that became lazy — now Karta's
   own act), a new shell test forked 800× and blew the 32s suite budget, and
   three files were not gofmt-clean. NOTE for future archives: `task verify`'s
   Playwright step starts only Vite, so the 5 `session-panel` specs (they read
   the REAL daemon's ward list) fail with the stack down and pass 5/5 with it
   up — run them separately against a live daemon.

0. **DONE 2026-12-02 — "I don't want noise; I want to see the agent working"
   (uncommitted, verified: 228 Playwright, 98 unit, svelte-check 0, build OK).**
   Evidence `/tmp/karta-noise/50-live-card.png`.

   **Diagnosis, measured on a live run:** the thread showed NOTHING while the
   agent worked — four competing busy signals (header "Analyzing…" spinner,
   "Running the full pipeline…" dots, composer "Taken…", each in 3 status
   roles = triple announcements), the empty-state welcome banner covering the
   sent message, and `animating: []` in the chat. All the life was in the
   side panel. The Work panel itself was excellent; the thread was dead.

   **Fix (Modern Web Guidance: `spinner`/`progress` — native semantics, one
   calm signal, compositor-only motion, reduced-motion respected):**
   - THE THREAD IS THE STAGE: one live card (`article.working`, aria-label
     "Assistant is working") directly under the user's message, rendering
     the agent's CURRENT narration line + tool calls from the SAME
     `deriveLive(timeline.events)` the Work panel reads. `LiveNarration`
     gained a `compact` prop (thread shows the newest line only — "not a
     log"; the rail keeps 4).
   - The card is gated on `runLive` (this client's send in flight OR the
   engine's live run) — the WHOLE run — not on the user row's arrival: the
   row lands seconds before the first frame and a card that vanished there
     left the thread blank.
   - `live-activity.ts` gained a heartbeat: every frame (engine lines too)
     sets `executionId` + `lastFrameAt`; `thinking` is true while frames
     flow but nothing is narrated → the card says "Thinking…" during a long
     first model call instead of lying ("Reading your question…"). Frames
     with no execution_id (older streams) attach to the run.
   - ONE voice moves: header chip is static text ("Analyzing…" as TEXT
     during a run — it must still hide the stale decision, G3 F5 — never a
     spinner); composer says one thing ("Steer the running research…");
     empty-state banner never while a run is live.
   - `ContextPanel.running` = frame-driven (`liveActivity.executionId`) with
     the roster as fallback — the roster lags a send by up to 4s and showed
     "0 steps" during a live run.
   - `liveToolVerb` NEVER embeds the tool name (the card renders "verb ·
     name"): "Called ward_list ward_list" → "Called ward_list".
   - Chat (non-research) pending bubble keeps `aria-busy` on its LABELLED
     region (the guide's allowed case).

   **Specs updated on their merits:** `sessions.spec.ts` 3 specs (stale
   decision still hidden; latest thinking in the thread; mid-send switch),
   `live-narration` (verb/name split), `chat-streaming` a11y (aria-busy
   kept). `workspace-panels` decision specs pass (were full-suite flakes).

   **Cleanup:** 13 probe sessions deleted from the operator's wards; 3
   wards my probes CREATED (`market-research`, `fragile-five-research`,
   `emerging-markets-research`) removed from the vault. Vault back to the
   operator's five wards; 8 deliverables intact.

0. **DONE 2026-12-01/02 — follow-up UI + session leaks (uncommitted, verified).**

   **Follow-up UI (the "messed up" thread on a second message).** Root causes,
   all fixed in `Chat.svelte` / `pending-turn.ts` / `session.svelte.ts`:
   a send rendered NO user bubble until the durable row landed — which a
   research session writes only AFTER intent analysis (3s+), so the message
   vanished and the PREVIOUS turn was marked live (its narration replayed as
   if it answered the new question). Fixes: an optimistic turn
   (`withPendingTurn`, keyed by seq so a re-sent message isn't confused; 8
   unit tests); `latestThought` reads only frames since `beginRun()`; the
   composer's acknowledgment keys on `sending` (engine truth) not the 4s
   roster — "Taken — analyzing your message…"; a terminal frame schedules a
   400ms transcript re-pull (the 120ms coalescer fired before the answer row
   existed); answer header drops the meaningless `root` and styles Thinking
   as a disclosure. Measured live: terminal frame → answer visible 13ms.
   `sessions.spec.ts` "switching mid-send" now pins the corrected contract.

   **Session leaks (three, one root).** (a) `delete-ward-sessions` protected
   UNBOUND sessions — a rule from when the only unbound session was the one
   persistent shell; "New Research" creates a fresh unbound shell per click,
   so every abandoned shell was undeletable forever. Contract **0.11.0**:
   unbound research sessions are ordinary and deletable; protected = Quick
   Chat, wardens, busy. UI `canDeleteSession` aligned. (b) The root
   execution row is opened 'running' by the SENDER before anything runs;
   any failure before the engine owns the run left it open forever (roster
   "working", Steer offered, deletion refused). `store.AbandonExecution`
   (closes only still-running rows) now guards every early return in
   `chat.runExchange` and `researchpath.go`. (c) `AgentEngine.IsLive`
   (the `cancels` map — the one independent truth) + `store.ReconcileGhostRuns`
   on every roster read. **Race caught live**: a root legitimately sits
   'running' during intent analysis BEFORE the engine registers the run —
   closing it there fought `EnsureSession`'s reopen and left it running
   forever. The reconcile therefore closes a root only when the engine is
   not live AND no intent execution of the session is running AND the row
   is older than 5s. Panic-isolated in the handler: the roster must never
   be taken down by the reconcile. Proven live: a browser closed mid-analysis
   → ghost closed on the next roster read past grace; a detached live run
   (F-23) untouched until its own finish. All 19 test shells deleted (204).

   Verified: 37 backend packages ok, lint 0, gates OK, Go+TS codegen zero
   drift, 98 unit, 228 Playwright. The ONLY failures are the 5
   `session-panel` specs, blocked by the item below.

0b. **OPEN — the operator's session lost its ward binding.**
   `research-1796143373998121441-1` has `ward = NULL` (no `ward_left` in the
   timeline; last `ward_entered` 22:22:59; every other bound session intact;
   no unbind logged; no spec clicks Leave on a real session; the delete/
   cancel paths never touch `ward`). Cause NOT identified — do not guess.
   Awaiting the operator's OK to restore `ward='india-econ-factcheck'` on
   that one row (or any message in the session re-enters via the binder).

0. **RESOLVED 2026-12-01 — "session completed but no response came out"
   (two independent root causes, both fixed and proven):**

   **(a) Frontend swallowed the answer.** The run DID produce the 3,630-byte
   final answer (seq 215, 20:55:12, "Gap closed… Morgan Stanley, 1 Aug
   2013") and `run completed` fired; the browser fetched it (`after=215`)
   and never rendered it. `Chat.svelte` files a tool-free root assistant row
   as an *answer* only when `open.size === 0` (no delegation awaiting its
   result). The 18:34:20 `delegate_research-agent` call (seq 163) opened a
   delegation whose child was **orphaned by the Air restart at 18:43:30**
   (marked `cancelled`) and **never got a `tool` result row** — so the
   tracker held it open forever and every later root answer became an
   invisible tool row. Fix: `openDelegationTracker.bindExecution /
   closeSettled` (`steps.ts`) — each delegation call is bound to the child
   `execution_id` on the next row and closed when that execution is
   terminal, result row or not. Proven on the real session: both swallowed
   answers render; 233 Playwright green. *Backend follow-up:* the boot
   orphan sweep should also write the missing delegation result row so the
   transcript is self-consistent for every client, not just this repair.

   **(b) The daemon was DEAD since 16:36:46 — SIGSEGV in the embedding
   tokenizer.** Air stayed up as a zombie parent and never rebuilt, so
   every request got `http=000` (this also caused the flaky full-suite
   runs: the ward list was empty). Root cause, reproduced deterministically
   (0.14 s, single-threaded): fastembed-go v1.0.0 calls
   `sugarme/tokenizer` **`EncodeBatch`**, and the pinned pseudo-version
   `v0.2.3-0.20230829…` has `nSecond := len(pairEncoding.GetIds())` in
   `TruncateEncodings`/`LongestFirst` **unguarded** — `pairEncoding` is nil
   for every single sequence, reached only when the input **crosses the
   512-token truncation max**. Boundary measured: 25 repeats of a 14-token
   sentence = 502 tokens fine; **26 = 522 tokens → SIGSEGV** on the
   library's own goroutine (uncatchable). Queries/snippets never hit it;
   the distiller's whole documents always did. Fix: `go.mod` pins
   `github.com/sugarme/tokenizer v0.3.0` (upstream fixed: `nSecond := 0;
   if pairEncoding != nil {…}`). Guards: `alaya/gomod_test.go`
   (`TestGoModPinsFixedTokenizer`, never skips) + `alaya/
   tokenizer_truncate_test.go` (real BGE tokenizer, the 522-token case).
   Both proven to FAIL/crash against the buggy pin. Verified: 37 backend
   packages ok, lint 0, gates OK (`CONTRACT_CHANGE=1`), daemon rebuilt,
   **distiller pass completed at 17:17:23 with the daemon still up**.
   Theories tested and DISCARDED along the way (recorded so nobody
   re-chases them): concurrent `Embed` across worker/distiller/recall
   (`-race` clean), empty/whitespace inputs, BPE cache (BGE-small is
   WordPiece), `Merge` sharing.

1. **Restart the dev stack** (stopped for verify) — in a command SEPARATE
   from any kill: `(cd backend && setsid nohup env CGO_ENABLED=1 ~/go/bin/air
   -c .air.toml > /tmp/air.log 2>&1 < /dev/null &); (cd frontend && setsid
   nohup pnpm dev > /tmp/vite.log 2>&1 < /dev/null &)`. Then open the
   Memory view → Graph: the operator's 69 relationships carry their summary
   live (7 retired labels in use, visible with the re-accept path).
2. **The operator's call — the tracked `backend/zbotd`** (2026-11-25) is
   SIX wire kinds old (both renames, health, the types surface, the browse
   surface, the relationship detail). NOT rebuilt (never commit a rebuild).
   Rebuild and commit once or drop the artifact.
3. **The next change** — on the operator's word (§2 lists the candidates).
4. **Recall follow-ups**: the worker embeds resource-index records too (no
   kind predicate); kind-scoped recall's vector candidates come from a
   kind-agnostic top-100.
5. **`chat.default-model`** — the one open contract gap.
6. Small: the operator's write-once seed `~/.zbot/config/prompts/tools.md`
   still heads its memory section with the first retired capability name —
   user content, edit by hand; the chat's analysis chip clips at the 360 px
   centre floor; the 6 px separator's WCAG 2.5.8 status; the daemon log is
   not rotated; TUI slice 2; the macOS runtime entry path is unverified;
   linux-arm64 is not provisioned by the setup; not done from the ontology
   reviews — a lock-entry regression test for `Distilled`.
7. Then: the parked `agent-behavior-hardening` (delete the legacy loop —
   closes F-26; pin fabrication); soak on `adk`; S2
   `intent-contract-v2`; the receipts regex false positive; the
   operator's `research-agent.example.md` `tools: []`; vendoring the
   tokenizer lib's init.

## 4. House rules (learned the hard way, again)

**New this session (edges you can trust — G2, G2b, G2c, G2d):**

- **A rollback test needs something to undo.** The ledger's "rollback"
  test failed on its ONLY edge — which failed validation BEFORE any write
  — so the unfiltered zero proved nothing. Put a valid write FIRST in the
  same batch, then the failing one; assert the count UNFILTERED (a
  filtered read with a literal that matches nothing is vacuous), the
  restored bumps, and the absent marker.
- **A zero count reads the same as an absent table.** The v4 fixture kept
  the v6 ledger and the proof accepted a missing ledger afterwards. A
  faithful old-shape fixture DROPS every newer table and asserts the
  queries that MUST fail; the migrated database must HAVE the table (a
  successful count of zero), and the proof runs on a SYNTHETIC fixture on
  every run, not only on the operator's opt-in copy.
- **A "pointer decodes to the zero value" is a bug class**: JSON `null`
  into `int` left 0 — a cited slot. Decode into `*int`, reject nil; the
  same for any "missing means default" decode on an evidence path.
- **Probe the store with EVERY raw spelling.** The resolver collapses
  whitespace; the store only trims and lowercases — a declaration written
  `x  y` with the alias `x y` probed only the first spelling and let a
  second stored row's claim through. Index per normalized key, probe per
  raw spelling, refuse any claimant that is not the declaration's own row.
- **The empty string is not a session.** A sessionless unit bound `""` and
  `count(DISTINCT session_id)` counted it. Exclude empties in the
  aggregate (`CASE WHEN … THEN NULL`), never from basis or timestamps.
- **A call without an identity never converges.** Hashing a zero
  `CreatedAt` deduplicated two no-execution connects into one unit and
  inflated the confidence. Stamp the time BEFORE the id; a unit without a
  session or execution is appended once per call and skipped at
  convergence.
- **A refusal never authorizes.** "Any accepted `Usable`" let a refused or
  conflicting proposal carry its verb to the edge. The verdict must check
  `Refusal == ""`; retired, pending and undeclared verbs travel in
  SEPARATE lists so the correction can name each honestly.
- **The fake mirrors the real driver's rules — or it hides bugs.** The
  fake's `Neighborhood` returned ONE edge per neighbour pair (parallel
  verbs dropped) — the real driver returns every edge; a later fix made it
  repeat an edge met again at hop two — the real driver keeps `seenEdges`.
  Pin both: the RAW count AND the distinct ids, at depth one and two.
- **A relationship table is never a node pattern** (`MATCH (r:Relates)`
  is refused by the binder) — write `MATCH ()-[r:Relates]->()`. Found by
  the real-driver suite; the fake cannot find it. Keep the real-driver
  tests in EVERY round, not only at the end.
- **Aggregate in the database, in ONE query per question.** The summary
  materialized the ledger, then did one lookup per edge. Distinct sessions
  (empties excluded), min/max, basis counts and the creator-session
  membership are each one batched query keyed by `IN $ids`.
- **Split at the budget, by reads and writes.** `relationship_store.go`
  crossed 500 LOC when the reads landed — `relationship_read.go` (reads)
  beside `relationship_store.go` (the ledger and Connect) is the seam.
- **A click-only path is tested BEFORE any keyboard use.** A later click
  leg ran after a keyboard selection had primed the same row index; the
  default must be −1 so the click is what sets the focus-return row, and
  Escape is pressed from INSIDE the surface (focus its Close button). Axe
  runs while the surface is OPEN. An Escape handler yields to an open
  modal (`dialog[open]`) — the topmost surface owns Escape.
- **A "fixed" frontend label needs the outcome at the label's own call
  site**: `describeCall(c)` without the matched outcome dropped the created
  endpoints from the step label although the data was in the store.
- **A success marker must be PRESENT** — `DeadLetter == false` is also
  true for a missing marker; on success the driver RESETS attempts to 0.
- **Pin WHICH unit carries an attribution**: "some unit has it" passed
  when the wrong one did; assert the exact expected string per unit.

**From the previous session (the ontology as data — six review rounds;
memory you can see — five):**

- **A scripted fold-in is not done until every file is checked.** Several
  edits in one python `edit()` call silently never ran (the call asserts
  every anchor and writes only at its end; a later anchor missed → NOTHING
  of that call landed — twice, in two rounds, found by the reviewer). After
  every scripted fold: `git diff --stat` against the intended list AND grep
  each file for the key phrase. One file per call.
- **A refresh is never a navigation.** "Keep the old data while the new
  loads" is right ONLY when the target is the SAME entity — a Back or a
  breadcrumb to another entity must clear it, or a failed navigation shows
  the wrong entity under the new cursor. Likewise a latest-token alone does
  not stop a late answer: a newer navigation must ABORT and INVALIDATE the
  pending lookup (Playwright with a held response proves it).
- **"Fresh as of" is a claim about data on screen.** A parent must not stamp
  the time before any result; a pane stamps only when its own data lands
  visibly; a failed refresh keeps the previous data and says so; a health
  answer WITHOUT the field is "unknown", never "off".
- **Fails closed for posture.** A bind detector that maps "cannot parse the
  host" to loopback fails OPEN; only `localhost` and a loopback IP are
  loopback. A fixture seed must refuse an existing database at its REAL
  locations (current and legacy names) BEFORE anything opens or renames it
  — the first fix checked `<data>/db`, which is not where the database is.
  And `pkill -f "<pattern>"` in a compound command matches its OWN shell
  (exit 143, again): kill by a bracket pattern, in a command of its own.
- **A regression test must name the case that fails under the old code.**
  "Tested at exactly 20 and 21" passed with the old truncation logic because
  the anchors were #1, #11, #19, #21 — the failing anchor was #20. When a
  reviewer says "the test would pass without the fix", re-derive which
  input exercises the bug before adding the case.
- **Review rounds converge; each one finds smaller things — budget for
  them.** G2 → G2b → G2c → G2d → G2e/f: 7, 8, 5, 1, 0 P1s. Ask each
  confirmation round the SAME narrow question (fixed? test that fails
  without it? NEW defects only) and give it the fold-in diff + the
  dispositions. The round that found the real bug was the FOURTH (a stale
  legacy marker selecting the migration). Do not skip it to save time.
- **"Atomic", "fixed", "proven" are claims until a test fails without the
  fix.** Every disposition names its test; when a reviewer says
  "partial", the gap was always a test that passed under the old code.
  Build the fixture that FAILS first (the v4 SHAPE, the raw v10 meta
  table, the legacy-named marker), then fix.
- **The migration has TWO questions, not one**: REFUSE a newer database
  (the HIGHEST marker across every meta table that exists — current and
  legacy names — read BEFORE any rename/carry/DDL/write) and SELECT the
  migration (the marker that SURVIVED the carry — the current table's).
  Using the highest for both let a stale legacy `5` skip the v5 step on a
  v4 shape and stamp it v5. Both have raw fixtures.
- **A whole-node digest can be vacuous**: `RETURN m` comes back as a
  typed `lbug.Node` (`Properties map[string]any`), not a map — a type
  assertion to `map[string]any` yields nil and hashes nothing. Hash
  every field per table (JSON-encode values — `fmt.Sprint` + `|` cannot
  tell `['x','y']` from `['x y']`), print per-table digests so a mismatch
  names its table, and ASSERT the digest is mutation-sensitive (one
  changed field, one ambiguous list pair).
- **A second LadybugDB connection can read an older snapshot than a live
  writer**: a raw connection opened while another driver held the
  database did not see that driver's latest write. Proof and test helpers
  close the writer before reading through another connection.
- **`DROP TABLE` for a faithful fixture, never `DETACH DELETE`**: an
  emptied v5 is not v4. Probe the starting shape raw (the queries that
  MUST fail) before migrating it.
- **One rule, one place**: resolving a type reference (key verbatim,
  name/aliases normalized + case-folded, blanks excluded) lives in
  `internal/typeref` and is used by the service's collision check AND
  both drivers' resolvers — three copies drifted within one slice.
  `internal/domain` is stdlib-pure (`TestPurity`); `internal/textutil`
  stays one function — a new leaf package with an AGENTS.md and a test
  file is the right home (the gates require both).
- **Enforce a cap at ONE boundary** and count structured verdicts, never
  prose (`strings.Contains(refusal, "beyond the cap")` inflated the count
  when an unrelated refusal mentioned the cap). A snapshot that keeps
  pointers is not copy-on-write — a status mutation in place leaked a
  promotion through the fake's rollback.
- **A lock-bypassing "Locked" helper is for transaction bodies only**;
  preparation reads through the driver-locking variant and the
  transaction rechecks. Hold the service mutex through the driver COMMIT
  (an operator decision could retire a type between preparation and
  commit); the driver still revalidates every assignment, new rows too,
  after the batch's own promotions — defense in depth is a test
  ("prepare → retire on the driver → commit refused").
- **Contract-first means the contract carries EVERY behaviour the handler
  has**: the 403 on an exposed bind and the typed acceptance codes were
  P1s twice. `CONTRACT_CHANGE=1 task codegen`, then exercise the new
  response through the GENERATED client in the server test.
- **The web client sends no bearer by design** — say so in the card
  (401 → the token hint; 403 `token_required` → the exposed-bind hint)
  and test both; validate every PATCH answer (the decided id + the fields
  shown; enum codes) before showing success.
- **Limits clamp silently**: both drivers clamp a list limit above 500 to
  100 — a collision scan with 1000 read 100 of 128 accepted types. Pass
  the domain constant.
- **An edit script that aborts on one bad anchor skips every edit AFTER
  it — and a conditional `edit(...) if False else None` skips the whole
  call**: two design.md fold-ins silently never ran and were caught only
  by a later grep. After every scripted fold: `git diff --stat` against
  the intended list AND grep for the key phrases.

**Carried forward (still true):**

- **A lane that "runs" is not a lane that ranks** — `QUERY_VECTOR_INDEX`
  returns insertion order; `ORDER BY distance` yourself; `FLOAT[E]` reads
  back float32. **Real embeddings are opt-in by the task**
  (`ALAYA_RECALL_REAL=1`), one real embedder per test process, never
  closed under a live recall. **The sources are what the network serves**
  — probe them live; pin every digest; stage → verify → smoke → rename.
  **The setup lives in the daemon binary** (`zbotd --setup`; the CLI
  spawns it). **The budget is a living constraint** (parallelism IS the
  budget; real-driver tests gated by `ALAYA_DRIVER=ladybug`).
- **The name is Alaya.** Each rename is a full change with two-generation
  seams (rule 5.7's explicit list). **A meta table rename runs BEFORE
  anything reads meta** (`legacy_meta_test.go` locks the order). **Prove
  a data migration on a COPY of the real database** — now: clone the
  supplied copy, never migrate it in place. **The daemon has no lock** —
  stop every daemon before the first start of a renamed build.
- **A `tea.Cmd` never touches the `Model`**; never `tea.NewProgram` in a
  unit test; a package-level `TestMain` that exits 0 runs ZERO tests and
  prints `ok` — gate per test. **A fixture user `t.Cleanup`s its stop.**
- **The budget gate is a WARM-run budget** without `-race`; warm the
  suite once before judging; never raise the line on a cold reading.
- **The fixture recipe for a throwaway daemon**
  (`internal/apiconformance/daemon.go`): `CGO_ENABLED=1`; `<home>/config.yaml`
  STRICT (`engine: eino`); the embedded core loads its official `fts`
  extension from `~/.lbdb/extension/…` (seed a fake `HOME` from it;
  `task setup:alaya`); start from `backend/`; the tokenizer cache follows
  `HOME`; stop = cancel → SIGTERM → wait → SIGKILL.
- **A FOREGROUND child shares your process group**; `exec.CommandContext`
  cancels with SIGKILL; `case <-ch:` on an `error` channel is a discard.
  **A detached-start test registers its reaper BEFORE any `Fatal`**; a
  test binary is the stand-in for a daemon that exits at once.
- **Run `task verify` with the stack STOPPED** — kill with the bracket
  pattern `pgrep -f "[a]ir -c|[t]mp/air/zbotd|[v]ite.js"` in a command of
  its own (a kill loop in a compound command killed its own shell, exit
  143); a concurrent Playwright run starves verify of inotify handles.
- **`scripts/backend-gates.sh` calls bare `task`** — `PATH="$HOME/go/bin:$PATH"`;
  every backend task needs `dir: backend`; `go build ./cmd/x/` without
  `-o` drops a binary in the cwd. **errcheck's `check-blank` flags `_, _ =
  f()`**; errorlint wants `%w`. **Goroutine suites run under `-race`.**
- **Rule 5.5b matches the import TOKEN**; rule 5.7 flags the retired
  names ANYWHERE outside the seam files — including a test's legacy
  table name and a signoff quoting the operator's seed heading: put
  legacy-named fixtures in the seam file and paraphrase.
- **The generated client's `…WithResponse` variant of a stream does
  `io.ReadAll`** — streams use the raw `Client` + `sse.Stream`.
  **Two-sided coverage is per `clients:`.** **Spec deltas assert only what
  the handler does.**
- `openspec validate <name> --strict` is positional; requirement text ≤
  500 chars (move the code lists into scenarios). Reviewers are read-only
  with NO shell: diffs to `/tmp/*.diff`, SUPPLY the command output they
  ask for. **Stage explicitly** — never `git add -A`; **`git checkout --
  file` on an UNSTAGED edit discards it** (it ate a Playwright spec once).
  Push when the operator says.

## 5. Key files

```
openspec/changes/archive/2026-11-29-distill-relations/{proposal,design (D-R1–D-R12),tasks,findings (G1, G1b, G2, G2b, G2c, G2d),signoff}.md + specs/{api-contract,alaya-distillation,alaya,memory-browse}/spec.md
contracts/openapi.yaml (0.6.0: GET /api/knowledge/relationships/{id} → RelationshipDetail; Relationship gains support/basis/first_supported_at/last_supported_at/type_status); contracts/conformance-scenarios.json (21 scenarios / 3 gaps)
backend/alaya/{apply.go (the verdict switch with Retired, EntityUpsert.ID, the overlay kept),apply_relationships.go (relationVerdictLocked — a refusal never authorizes; declarationIndex — two passes, every raw spelling probed; evidenceRecords),apply_types.go (the kinded preflight),kg.go (Connect → ConnectReporting → ConnectObserved; ConnectResult.CommittedIDs),tools.go (Dispatch's affected),browse_relationship.go (BrowseRelationship — reads only),relationship_test.go (both drivers),relationship_helpers_test.go,fake_relationship.go,AGENTS.md}
backend/alaya/internal/ladybug/{relationship_store.go (the ledger write, observeLocked, contributionID, nondedup, ConnectObserved),relationship_read.go (GetRelationship, the bounded scan, FillRelationshipSummary aggregated in the DB, RecordsFor, EntityClaimants),apply_store.go (the relationship loop rechecks the verb after Accepts),schema.cypher (v6: RelationshipContribution, no backfill),ontology_test.go (proveCopyMigration shared by the operator-copy proof and TestOntologyCopyProofOnAV4Fixture),relationship_rollback_test.go (the ledger's rollback unfiltered)}
backend/distiller/{extract.go (slotMap; slots as *int),prompt.go (relationship rules, relation definitions in the snapshot),distiller.go (correctionInstruction kinded — RETIRED named),relation_governance_test.go + testdata/relation-governance.json (14 cases; evidence compared by id; requested_session pins the attribution),governance_test.go}
backend/internal/domain/{memory.go (Relationship summary, RelationshipContribution, EntityClaims, BasisConfidence, StrongerBasis, ProvenanceFor),distillation.go (UndeclaredTypes.Retired, ConnectResult)}
backend/internal/server/{memory_handlers.go (GetKnowledgeRelationship),memory_test.go}; backend/cmd/zbotd/alaya_reader.go (adapter Relationship)
frontend/src/features/memory/{RelationshipInspector.svelte,GraphPane.svelte (selectedRow on every activation),Neighbourhood.svelte}; frontend/src/features/chat-stream/{steps.ts (parseConnectOutcome),WorkSteps.svelte (describeCall with the outcome)}; frontend/tests/{memory-browse.spec.ts (14: the inspector — held answers, unregistered, the pending attribution, click-only focus, axe while open),work-recall.spec.ts}
docs/product/product-context.md; docs/development/cli.md; docs/architecture/memory-graph-ladybugdb.md (the ledger section); docs/karta-feature-deck.html (29 slides)
openspec/changes/archive/2026-11-29-memory-browse/{proposal,design (the UI plan first-class),tasks,findings (G1, G1b, G2, G2b, G2c, G2d),signoff}.md + specs/{api-contract,memory-browse,desktop-shell}/spec.md
backend/alaya/{browse.go (BrowseRecall/BrowseHistory/BrowseAbout — the walk, the end-point truncation),open.go (LegacyDirNames),browse_test.go (parity on the keyword+graph lanes; the chain at 20 and 21 from #1/#10/#20/#21),AGENTS.md}
backend/internal/server/{memory_handlers.go (guardBrowse before binding, typedBindingError, writeBrowseError, browseID/withinLength in characters),memory_test.go,server.go (guardBrowse outside guardMutations; HandlerWithOptions)}
backend/cmd/zbotd/{main.go (exposedBindFor fails closed; the seed branch before alaya.DataDir),seed.go (seedTargetFresh over current+legacy names; revisions),alaya_reader.go,bind_test.go}
backend/internal/apiconformance/{daemon.go (the seed step with the fixture's env),scenarios_browse.go,testdata/memory-seed.json (two neighbours, a corrected record)}
backend/internal/typeref/{typeref.go,typeref_test.go,AGENTS.md}   # THE resolver rule (knowledge-ontology)
frontend/src/features/memory/{memory-rules.ts (grouped neighbours, the layout, the cursor, the latest guard, markerId),Memory.svelte,SearchPane.svelte,RecordCard.svelte,GraphPane.svelte,Neighbourhood.svelte}; frontend/src/features/chat-stream/{steps.ts (parseRecallOutcome — strict),RecallOutcome.svelte,WorkSteps.svelte}
frontend/src/shared/api/client.ts (the browse calls with AbortSignal; abort-as-silent incl. a body-read abort); frontend/src/app/{App.svelte (view 'memory'),Sidebar.svelte (the Memory row, aria-current)}; frontend/src/entities/session/session.svelte.ts (knows)
frontend/tests/{memory-browse.spec.ts (13: both scenarios, every state, keyboard, rail, drawer, axe, the debounce under a paused clock, unmount + body-read aborts, failed Back, the held lookup),work-recall.spec.ts,unit/memory-rules.test.ts}
docs/karta-feature-deck.html; docs/development/cli.md (Browsing memory); docs/product/product-context.md; docs/architecture/memory-graph-ladybugdb.md (the read surface)
openspec/changes/archive/2026-11-29-knowledge-ontology/; openspec/specs/{alaya,alaya-binding,alaya-contracts,alaya-distillation,alaya-recall,alaya-tools,api-contract,desktop-shell,memory-browse}/spec.md
openspec/changes/archive/2026-11-29-{memory-recall-embeddings,rename-khosha-alaya,rename-chitta-khosha,tui-observe}/; openspec/changes/archive/2026-11-28-{contract-parity,daemon-parity-2,web-replay-parity,cli-foundation,cli-lifecycle,rail-peek,client-conformance}/
~/.zbot/data/alaya   # the operator's graph at v6: ~1,420 records / 83 entities / 69 relationships / 110 record contributions; the ledger EMPTY until the next distillation; registry at the final shape (24 types; 7 legacy relation labels retired, in use)
~/.zbot/data/cache/{onnxruntime/1.16.1/linux-amd64/libonnxruntime.so.1.16.1, fastembed/fast-bge-small-en-v1.5/}
```

## 6. Starter prompt (paste into the new session)

```
Read docs/SESSION-HANDOFF.md first — it has everything from the last
session: EDGES YOU CAN TRUST (distill-relations shipped after four review
rounds: contract 0.6.0 — one edge with its derived summary, its type's
definition and its bounded contribution ledger; schema v6; relation types
through the proposal loop; a refused proposal never authorizes; a retired
verb's one correction; evidence by preserved slots; knowledge_connect in one
transaction; the Relationship inspector and the Work tab's connect step),
after MEMORY YOU COULD SEE (memory-browse, five rounds), THE ONTOLOGY IS
DATA (knowledge-ontology, six rounds) and semantic recall; the capability is
Alaya; the queue is EMPTY; the binding decisions (D-O1–D-O12, D-MB1–D-MB11,
D-DR1–D-DR12 taken), the open items, the house rules (a rollback test needs
something to undo; a zero count reads the same as an absent table; probe
every raw spelling; the empty string is not a session; the fake mirrors the
real driver or it hides bugs; a relationship table is never a node pattern),
the file map.

First: restart the dev stack (separate command from any kill), open the
Memory view → Graph on the operator's real graph and inspect a
relationship.

Two things are mine to decide, do not do them for me: (1) the tracked
backend/zbotd is six wire kinds old — rebuild and commit once, or drop the
artifact; (2) the next change. The candidates are listed in §2 (symmetric
verbs, inverse mappings, a path tool, a `zbot memory` CLI command, an Alaya
SSE topic, operator edit/delete for records and edges, bearer-backed LAN
reads). Propose one (openspec propose, G1 → apply → G2 → confirmation
rounds → verify) on my word. Decisions D-O1–D-O12, D-MB1–D-MB11 and
D-DR1–D-DR12 are taken; the next change's are not.

Decisions already taken (D-U…, D-T…, D-P…, D-R…, D-C…, D-L…, D-M…,
D-G…, D-N…, D-W…, D-T1–T6, D-K1–K8, D-A1–A8, D-MR1–3, D-E1–8,
D-O1–O12, D-MB1–11, D-DR1–12) are not re-asked. Watch the budget gate:
29.2–29.9 s of 32 warm; never raise the line; 33 s is my call. Stage files
explicitly — never `git add -A`. Push only when I say (123 commits are
waiting).
```
