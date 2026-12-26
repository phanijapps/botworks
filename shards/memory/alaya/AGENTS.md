# alaya

Alaya is the core the harness uses to
continuously evolve: one capability holding two first-class domains —
**memory** (experiential, subject-centric records about the user) and
**knowledge** (the entity/relationship graph of the user's world) — in
ONE LadybugDB database at `<data-dir>/alaya/` (default
`~/.zbot/data/alaya/`), disjoint from `zbot.db` (conversations only;
alaya never reads or writes it).

## Responsibilities

- Implements `domain.MemoryStore` + `domain.KnowledgeGraph` (kernel seams
  in `zh/domain/memory.go`).
- Exposes the eight agent tools (`memory_remember`, `memory_recall`,
  `memory_revise`, `memory_history`, `knowledge_connect`,
  `knowledge_find_entities`, `knowledge_about`, `knowledge_schema`) through one
  `Dispatch(ctx, tool, args, hostctx)` — transport-neutral (identical
  schemas in-process and over MCP later).
- A rejected write names the accepted shape (26): an unknown top-level
  field error lists the payload's fields (`DecodeAlayaWrite`), and a
  missing or mis-shaped `observations` names the key and the array of
  `{kind, content}` objects under it — never "pass an ARRAY" alone, which
  the layer above refuses.
- Evidence-aware writes: contribution-identity idempotency, converging
  confidence `c' = c + (1−c)·α`, `ignored_superseded` (corrections are
  never resurrected), revisions inherit kind, agents never delete.
- One `AlayaToolInvoked` timeline event per tool call (best-effort).
- Conversations never write alaya directly: session content arrives only
  as distilled artifacts from the distillation job through the trusted
  seam (`source: distiller`).

## Boundaries

- Only `alaya/internal/ladybug/` imports `github.com/LadybugDB/go-ladybug`
  (cgo, vendored at `third_party/go-ladybug` via go.work + replace).
- Imports only kernel packages downward (`zh/domain`,
  `shards/engine/config`, `zh/eventbus`, `shards/tools`); no kernel
  package imports alaya — the composition root (`cmd/zbotd`) wires it.
- Tool inputs never carry `id`/`provenance`/`status`/timestamps/
  `mention_count`/`last_confirmed_at`/`embedding` — host-assigned, agent
  attempts are `invalid_input`.

## Agent tool plane

`System.ToolProvider(fallback)` exposes the eight tools on the kernel
`tools.Provider` seam (`engine.go`); `alaya.HostContextKey` is how a
caller stamps session/execution/agent identity into the call context —
missing fields fall back to the configured default (source: agent,
root). The composition root merges builtin + alaya via
`tools.Multi`.

## Distillation markers and seam events

`MarkDistilled`/`DistillationMarkers` persist the distiller's
per-session checkpoint in alaya's metadata (`distilled:<sessionID>`,
attempts + dead-letter + **why** — `Reason`/`ErrorCode` on a failed
attempt, written by `MarkDistillationFailure`; additive JSON, an old
marker decodes with both empty). A success or a dead-letter marker is
terminal; a failed-attempt marker (`attempts > 0`, not dead) is retryable
and is replaced by the success on commit. `RequeueDistillation` clears a
dead-lettered or retrying session's marker so the next pass distils it
again (A4 — refuses a success as terminal (`ErrAlreadyDistilled`) and an
unknown session as not-found). `EmitOperator` puts one operator action on
the Timeline as an `alaya_tool_invoked` event (ids only, never content). Trusted-seam writes (`Remember`/`Revise`/
`Connect`) emit exactly one `AlayaToolInvoked` event ONLY when
`source == distiller`; the agent/user path emits via Dispatch — one
event per logical operation either way. Entity upserts do NOT emit
(deliberate: they are idempotent merge steps, not evidence writes).

## Entrypoints

- `alaya.DataDir(dataDir)` — THE resolver of the database directory
  (`<data-dir>/alaya`): it performs the one-time rename of the most
  recent legacy directory present — `<data-dir>/khosha`, else
  `<data-dir>/chitta` (rename-chitta-khosha D-K3, rename-khosha-alaya
  D-A3; the daemon has no lock — stop every daemon, including air and
  `go run`, before the first start of the renamed build; a legacy
  directory left next to `alaya/` is reported by `LegacyDirs` and the
  daemon logs it, never removes it). Never join the path by hand.
- `alaya.Open(dir, Options)` — open/create the database at the resolved
  dir, returns the `*System` implementing both seams. At open, a
  pre-rename database's meta table (`KhoshaMeta` at v3, `ChittaMeta` at
  v2) is renamed to `AlayaMeta` (graph schema v4: one `ALTER TABLE …
  RENAME`, the copy-and-drop fallback only if the target already exists)
  BEFORE anything reads meta.
- `alaya.Tools()` / `alaya.ToolNames()` — the closed tool inventory.
- `System.Dispatch` — single entry for tool calls.

## Recall pipeline (add-chitta-recall-quality, archived under the former name)

Native lanes → RRF (config weights) → utility blend (recency ⊕
confidence ⊕ mentions) → rerank (pluggable; degraded until fastembed-go
ships a reranker) → MMR (λ, over stored embeddings). Keyword lane =
native Okapi BM25 (FTS extension, Porter stemmer) over
`normalized_content`; vector lane = native vector index over the fixed
`FLOAT[E]` embedding column (schema v4; v1, v2 and v3 databases migrate at open).
The background producer (fastembed-go, bge-small-en-v1.5) embeds
records and queries; its failure degrades to keyword+graph recall,
never an error. Tuning lives in `alaya.recall.*` config; the golden
harness (`alaya/internal/recalleval`, `task test:alaya:recall`)
gates recall-affecting changes with nDCG@10/MRR@10 floors.

## Realms (knowledge-graph R1)

Every record and edge belongs to ONE realm (`domain.MemoryRealm`:
`user` — the operator's own model; `shared`; `legacy` — the backfill's
orphans, outside every default scope; `ward:<name>`); an entity is global
vocabulary with a visibility set, private only when the operator says so.
The rules live in `zh/domain/realm.go` so BOTH drivers apply the same
ones (`realms.go` here is the aliases). A write lands in `host.Realm`
(empty = `user`): the distiller's source derives it from the session's
ward, the engine stamps it on every tool call as `domain.RunScope.Realm`
(`alayaTool.Exec` reads it), the resource index writes `user`. A read names
its realms in `Scopes`: **empty = `{user, shared}`** — the Quick Chat
posture, never a ward, never legacy, never everything; `operator` sees
every realm (the browse surface forces it; the read TOOLS force the run's
`domain.ReadScopes(host)` after decoding, so a scope is never the agent's
to choose). Records and edges filter by realm in every lane, in `History`,
`About`, `Neighborhood`, `RecordsMentioning`; a private entity is
invisible outside its realms (`ResolveEntity`, `SearchEntities`, the
neighbourhood's far nodes). Dedup (`FindActiveByContent`) is per realm:
the same words in another realm are a new record. `subject` is a closed
set (`user | agent | environment`; the resource index's `resource:` keys
exempt) — anything else becomes a `topic:` tag. `BackfillRealms` assigns
every pre-realm row once, by the session's ward (gone → `legacy`; no
session → `user`; an entity is born where its earliest reference is).
Drivers: `RealmBackfillRows` / `AssignRealms`; schema v7.

**Operator forget (R4)** — `forget.go`: a record, an entity (with its
edges, ledger rows and mentions), an edge, or a whole realm (`ForgetRealm`
— the ward-deletion cascade, R3; `user` and `shared` refuse). Hard
deletes in one transaction with every reference cleaned up (contributions,
edge ledger citations, `entities` lists, `Mentions`, supersede links); an
edge left with no evidence reads `unrecorded`. An unknown id is a
not-found refusal; one `alaya_tool_invoked` per forget carries ids, never
content. Agents never forget — the four DELETE routes are operator-guarded.

**The relationship gate, corrected (B1 v1, B8, B9)** — `relationship_quality.go`:
a declared alias that already names another entity is stripped and reported
as a merge candidate (the batch no longer dies on a merge hint — the
"Acme" / "Acme Corporation" split cannot get worse); a declared NAME
that is one stored row's alias RESOLVES to that row and is reported (B1 v2
— v1 refused the whole batch as ambiguous, and the first real re-queue
showed it as a dead-letter loop: the model named a model variant, a stored
alias of the base name, the only way it could, on every retry; the entity
loop's `ResolveEntity` already resolved it — the refusal ran first). A
name that another row ALSO carries as a stale alias (as a store may hold
it: `acme` a row and `Acme Corporation`'s alias) commits with a merge-candidate note;
`refuseContestedAliases` keeps the one alias refusal that is real — two
rows claiming the name (`apply_relationships.go`). `safeAliases` compares an
alias against the declaration's RESOLVED row, not its spelling — an alias
naming the row the declaration resolved to is redundant, not a collision
(a variant tag resolved to its base name, and the model's alias — the
base name — read as "already names another entity"). An endpoint the
batch did not declare binds to a known entity by exact name or alias
(`storeEndpoint`, never an omitted one); evidence is verified by content
(`evidenceRecords`: a citation naming neither endpoint is not evidence; a
miscounted INTEGER citation is rescued by the observation naming both
endpoints, basis implied; no citation or a garbage one never is). The fake
driver resolves a canonical name before any alias, like the real one. A citation naming
NEITHER endpoint is the model's lazy claim — the edge is kept at the
IMPLIED basis and reported (the live fixture cites "Uses npm as the
package manager" for "Acme uses pnpm"); a citation naming no endpoint is
never *stated* evidence.

**An evidence model that fires (X1, X2 — `semantic.go`)** — after the
exact-content match misses, a write with a warm model embeds the
candidate and asks the vector lane: ≥ 0.95 cosine (same realm, kind,
subject) MERGES as the exact match would — a second source, the
converging confidence at last; 0.80–0.95 creates the record with
`Related` naming its near duplicate for the operator; a CORRECTION
supersedes the nearest active record of its realm ≥ 0.86 through the
batch's own transaction (`ObservationOp.Supersedes`), and with none is
tagged `correction:untargeted`. A cold model is the exact-match world.
Every decision is a report line. The producer's model is shared with the
write path behind one lock (`lockedEmbedder`; the System's embedder
lives in an atomic cell because the write path reads it inside the
system lock).

**The three numbers are measured, not guessed** (`calibration_probe_test.go`,
over the STORED vectors of a read-only copy of the owner's store,
BAAI/bge-small-en-v1.5 — the probe prints, a person labels, and nothing
from that store — neither its size nor its pairs — is committed):
- for the distiller's and the agent's records, DISTINCT facts about one
  subject reach 0.898 and a true restatement in other words lands at
  0.886 — below them. The model cannot tell a paraphrase from a close
  relation, so those are never merged, only flagged (0.80, where the
  agent's genuine restatements begin). What merges is the near-verbatim
  (0.996 and up): the bar sits at 0.95, in the empty band;
- a correction's right target scored 0.885 and a wrong one 0.813 (of
  eight): a wrong supersession hides a correct record, an untargeted
  correction is only tagged — the bar sits between, at 0.86;
- the THIRD number, a promotion vote's definition
  (`PromotionDefinitionAbove`, `calibration_definitions_test.go` keeps
  the set): a genuine rewording of a seed definition lands at 0.844–0.998
  and DIFFERENT meanings come closest at 0.817 (`member_of` against
  `part_of`) — a band 0.027 wide. The guess, 0.85, sat above the lowest
  rewording and refused a real one as a conflict, the failure B3 exists
  to end; the bar is 0.83, the midpoint. (The live votes were all verbatim
  echoes — the model repeats a definition it is shown — so the rewordings
  are written by hand, one per definition.) The retired types' shared
  boilerplate definition scores 1.0 across DIFFERENT types and never
  enters: a vote compares the SAME key's stored definition only.
- **dream records are not in the lane at all** — not as a near duplicate,
  not as a correction's target, and a dream write never so much as
  exact-merges with a first-hand record. A briefing quotes whole source
  lines: two ENTITIES' briefings score 0.95–0.99 against each other, and
  a briefing echoes the correction it quotes at 0.84. Their
  near-duplicates are the dream's own idempotency's business:
  `briefingsFor`/`covers` (`dream.go`) are by EVIDENCE — the same entity
  briefed twice from the identical eight records (0.9997 alike, differing
  by a hair in two lines) was a repeat the old text comparison missed. A
  stored briefing that cites everything the new one would is a repeat;
  one that does not is EXTENDED (a revision — one current briefing per
  entity, the old one superseded and kept). And an entity that has MORE
  than one briefing — the duplicates the text comparison wrote before
  this — is folded on its next dream: the newest is revised to the
  evidence the realm holds now and the others are REMOVED. The dream
  deletes nothing a user or the distiller wrote, only its own briefings
  that repeat another; one `dream_consolidate` event names them and the
  outcome counts them (`Consolidated`). A store's dozens fold one
  entity per dream until clean.

**The correction surface and a promotion that can happen (B2, B3)** —
`RetypeEntity` (operator-only; `PATCH /api/knowledge/entities/{id}`) sets
any ACCEPTED entity type by key or alias — the distiller may only narrow
(`refine`), so a mistyped entity stayed wrong forever; a proposed or
retired type is a typed refusal (`not_accepted`), an unknown one
`unknown_type`; one `entity_retype` event. A promotion VOTE matches on
name + parent + definition similarity (`sameDefinition`: verbatim, or
≥ 0.85 cosine with a warm model) — the verbatim rule left six proposals at
one vote each forever. The seven retired verbs return through the
operator's `PATCH /api/knowledge/types/{id}` (B3), not here.

**The graph lane is a graph lane (C1 — `graphlane.go`)** — the query's
1–3-grams match every entity's name and aliases through an in-memory
index (rebuilt on demand after any entity or ontology write; bounded at
50k; each gram is re-resolved by the store so privacy holds) — "acme
corporation" and "acme corp" resolve, where single tokens could
not. The records naming a matched entity ride `graph` as before; the
records naming a NEIGHBOUR one edge out ride a fourth lane, `graph-1hop`,
fused by RRF at `GraphHopWeight` (0.5) relative to the entity lane — the
first time a `Relates` edge influences recall. The golden floors hold on
the fake and the real model.

**Honest counts (B4)** — an entity's `mention_count` grows by the
observations of the batch that list it (`EntityUpsert.Mentions`), and
`RecomputeEntityCounts` resets every entity to what the active records
say, once at boot (it had counted batches: the `user` entity's stored
count was orders of magnitude below the rows referencing it).

**Mentions and the index tombstones (Q2, C2)** — `Mentions` is written
beside the normative `entities` array on every create and merge and
backfilled at open; `RecordsMentioning` walks it (an index walk, not a
scan). `PruneSupersedededResourceRows` removes the resource index's
superseded rows (most of the table at the time) — at boot and after every index
rewrite; no event (nothing an agent or the user wrote).

**The vocabulary (B5)** — the seeds grew: entity roots `document`,
`event`, `claim` (documents, events and claims were forced into
`concept`/`other`; the system had proposed those types and the
verbatim-vote rule blocked every one), and fifteen relation verbs the
content needed (`cites`, `ruled_on`, `enacted`, `asserts`,
`occurred_on`, `participant_in`, `founded`, `employs`, `subsidiary_of`,
`collaborates_with`, `derives_from`, `caused_by`, `targets`, `produced`,
`participated_in`). The seven retired legacy verbs return through the
operator's decision endpoint (B3), not here.

## The knowledge ontology (knowledge-ontology)

- **Types are data**: `OntologyType` (id "kind:key", key, name,
  definition, aliases, parent_key, status proposed|accepted|retired,
  origin seed|legacy|proposal|user, revision) and `TypeProposal` (one per
  type per session — the evidence); schema v5 in `ladybug/ontology_store.go`
  + `ontology_write.go`. Never a table per learned type.
- **The rules live in the service** (`ontology.go`, `ontology_proposals.go`):
  typed writes resolve an accepted type by key, name or alias and refuse
  anything else with the accepted list; refinement is narrow (an accepted
  ancestor narrows to the named accepted descendant — never a sibling,
  never bulk); proposals are evaluated with READS only (snake_case name,
  bounded definition, accepted same-kind parent, acyclic, depth ≤ 3,
  unique within the kind); a vote per distinct session matching name +
  parent + definition; the third matching vote promotes within the
  accepted cap (128; 64 pending); the operator's accept/retire carry
  typed refusals (`*OntologyRefusal`).
- **The distiller's single transaction** (`apply.go` + the driver's
  `ApplyDistillation`): `s.mu` is held through preparation AND the driver
  commit (the event is published after the unlock — no decision can move
  the registry underneath a batch). `prepareDistillationLocked` does
  everything with reads — the marker through the driver-locking `Distilled`
  (the transaction rechecks through `DistilledLocked`); the proposal cap
  is enforced here (the fourth and later proposals are refused by name,
  no vote written); an omitted entity that already exists gets no link
  from the batch under ANY spelling — the gate is the resolved id
  (mentions and relationships dropped, reported); (an undeclared type is a `*domain.UndeclaredTypes`
  BEFORE any write; observations prepared with an overlay of the entities
  about to exist); the batch carries the registry writes; the driver
  commits votes → accepted types → entities → observations →
  relationships → the marker in ONE transaction (a dangling endpoint
  fails the batch and the real driver rolls back); every entity
  assignment — new rows too — is rechecked after the batch's own
  promotions, so a batch prepared before a retirement is refused at
  commit. `UpsertEntityByName`, `UpsertEntity` (the service's typed write
  with a resolved reference — `EntityUpsert.ID` is looked up FIRST, then
  the normalized name; an upsert by an alias or an id bumps the row,
  never a duplicate) and the batch share `upsertEntityLocked`: one
  upsert implementation. Every refused, capped,
  omitted or skipped item is reported in the outcome's `Proposals` lines
  and the worker logs them; `affected_ids` are the committed record and
  entity ids plus the relationship type labels. ONE outcome event.
  Marker rule: a success or a dead-letter is terminal; a failed-attempt
  marker (`attempts > 0`, not dead) is retryable and is replaced by the
  success on commit. Relation-type proposals are refused at the service
  boundary (slice 3).
- **The operator's merge (B1 v3 — `merge.go`, the driver's `merge.go`)**: the
system reports duplicates, the operator folds them. `EntityDuplicates` lists
every other row that answers to an entity's name or aliases (a short name
beside the full name, `Acme` / `Acme Corporation`), each with the shared spellings.
`MergeEntity` is ONE driver transaction: records cite the survivor (their
derived Mentions edges follow), edges through the folded row are
re-pointed WITH their contribution units — what was asserted stays as
asserted — an edge between the two rows is a self-loop on the survivor and
is dropped, the mention count and visibility fold, the folded row's name
and aliases join the survivor when no OTHER row (not the folded one — its
own spellings are exactly what may move) claims them, and the folded row
is deleted. A merge MOVES evidence and adds none: a moved unit never
converges the target edge; the higher confidence stands. One
`entity_merge` event names both ids. The engine cannot bind an empty list:
the fold writes aliases and visibility only when there are any (the bump
path's rule).

**The apply family** splits that transaction by concern so each file
  stays under the LOC budget: `apply.go` prepares and commits the batch;
  `apply_relationships.go` resolves endpoints and drops an omitted
  entity's links; `apply_types.go` holds the batch's types;
  `apply_report.go` is the ACCOUNT — what was proposed, refused and
  capped, the write path's semantic decisions (X1/X2) as report lines,
  and the batch's one event.

- **Decisions** (`ontology.go`): accept applies to a `proposed` type or a
  retired/legacy name the operator has reviewed (the legacy definition
  promises it) — after revalidating the result: every ancestor accepted
  (`ancestor_not_accepted`), no key/name/alias collision with an accepted
  type of the same kind under THE resolver's rule (`shards/memory/typeref`;
  `name_collision`) — typed refusals (409s);
  retire to an accepted non-seed type without live children. The accepted-cap block is persisted as a proposal row with
  `session_id = accepted_limit` — sticky, so a later vote cannot
  auto-promote a blocked candidate; the operator decides.
- **Seeds**: the seven entity roots and ten relation roots with
  definitions (`ontologyRoots`); legacy names register verbatim as
  retired entries (frequency is not approval).

## Relation signatures (B6 — `signature.go`)

A relation declares which coarse entity roots its endpoints may take
(`from_types`, `to_types`; absent = unrestricted) — seed-declared in
`ontologyRoots`, the one list both drivers seed from; proposed and legacy
verbs are unrestricted. The gate checks each endpoint's root against the
effective verb's signature: a violation ("NVIDIA member_of Modi") is
REPORTED and the edge recorded at the IMPLIED basis — never silently
0.9, never a refusal in this version (mistyped endpoints make it fire
spuriously until the operator's retypes land). Inside the batch the
endpoints may not be written yet, so their roots come from the batch's
own upserts (`batchRoots`), else the store. The signature rides every
type out (`WithSignature`: the rows do not carry it) and the prompt shows
it beside each verb: `member_of — … [person|organization → organization]`.

## Trace to the message, and validity (A6, X3 — schema v8)

The distiller renders the transcript as `[seq] ROLE: content`; an
observation may cite `message` (the seq) and `valid_from` (a year, a
month or a day). The cited seq lands on the record's
`Provenance.MessageSeq` and its contribution (`citedSeq`), so "which
message said this" is answerable — before, all 398 live contributions had
`message_seq = nil`. `valid_from` is parsed (`domain.ParseValidFrom`)
onto `MemoryRecord.ValidFrom`; when a correction supersedes its target
(X2) the target gets `ValidTo = now` (`ObservationOp.SupersedesAt`) —
"switched from X to Y" becomes X, true until today. Recall drops records
whose `ValidTo` has passed unless `IncludeEnded` (which implies
`IncludeSuperseded`: an ended record IS its correction's predecessor).
Schema v8: `Memory.valid_from`, `valid_to` (nullable), ensured before any
reopen reads them.

## The dream cycle (F — `dream.go`, `dreamworker.go`)

The one place that reads memory as a WHOLE. The distiller extracts one
session in isolation; a dream re-reads related records together. What the
industry settled on, and what this takes: Generative Agents' trigger on
accumulated weight and its two stages (focal points → insights that cite
their evidence); Letta's sleep-time finding that precomputing what the
agent will need is worth real tokens at question time — so the first
phase is REHEARSAL, not cleanup; Letta's "agent reviews before applying" —
here the operator reviews anything that rewrites (nothing in the first
phases does).

**Phase 1 needs no model.** `PlanFocalPoints` ranks the entities memory
knows a lot about but has not connected: records weigh logarithmically,
the shortfall from the ~sqrt(records) connections a growing graph
predicts multiplies — a 3-record isolated entity is a pure question, a
50-record hub with 20 edges is not. Each focal point becomes a
**briefing**: its records, confident and recent first, one line each,
written as a DERIVED record (`source dream`, 0.5, tags `dream:briefing`,
`evidence:<id>`…, naming the entity) — a candidate under the ledger's
rule until corroborated, so a briefing never pollutes recall on its own.
A briefing never rehearses from another dream's output, and an entity
whose briefing already says the same thing is skipped: **idempotent** —
a dream only ever ADDS, nothing is mutated, nothing is deleted.

**The trigger** (`DreamDue`): a realm is due once it has records, then on
new material — 3 sessions or 30 records since the last dream, parsed back
from the marker `dream:<realm>` (its reason carries the counts it saw,
its attempts the dreams today); capped at 3 per realm per day. The
worker (`NewDreamWorker`, a 5-minute ticker) asks every realm with an
active RECORD (`RecordRealms`) plus every realm in the graph's
`by_realm` — not `by_realm` alone: before the realm migration every
entity was `legacy`, and two live realms with records and no entity of
their own were due for a first dream forever and never asked (found
2026-12-22, when asked how often the dream runs); the dream's event rides the realm's STABLE topic
`dream:<realm>` (each run's execution id is unique on the records).
`POST /api/memory/dream` is the operator's explicit dream (the cap does
not apply, and neither does the schedule).

**WHEN the worker may start a dream is the operator's schedule**
(`dream_schedule.go`; `~/.zbot/config/dream.json`, daemon-owned, read on
every pass, written only through `PUT /api/dream/settings`). Before
2026-12-22 the worker dreamed a realm the moment it was due, in the
middle of a session: the proposal's "idle ≥ 15 min" was never built and
"the operator can switch dreams off" had no switch. `DreamSchedule`:
`Enabled` (false: never; "Dream now" still does — an explicit request is
the operator's), `IdleFor` (default 15 min: a realm is due only after that
long with no run in progress and no new message — the worker asks the
store's `Activity`: executions still running, the newest message's age), and
an optional local-clock `Window` (an overnight window is allowed).
`Admit` is the gate, in that order, and the worker logs the reason only
when it changes. A settings read that fails logs and keeps the default
schedule; a missing activity probe means nothing is in flight. Two driver bugs it found: `ListRelationships` bound an empty
`$ids` on an edge-free graph (now guarded); a failed marker write is
reported, never fatal.

**Reconcile — the second phase** (`dream_reconcile.go`, after the
briefings). Three bounded passes over the realm's first-hand records,
each said once in the realm summary and in ONE `dream_reconcile` event
naming every record it touched:
1b. *consolidated* (no model, `flagged.go`): a first-hand record that
   backs a relationship OTHER records back too (`driver.RedundantEvidence`,
   over the evidence ledger) is tagged `consolidated` — its knowledge
   lives in the graph, the memory that has become long-term knowledge.
   Never the sole witness of an edge (forgetting it would strip the
   edge's evidence), never the dream's own records, over every realm.
   **The dream flags; the operator decides** — it deletes nothing.

1. *stale* (no model): a record no recall ever returned in
   `DefaultStaleAfter` (90 days) is tagged `stale` — a flag, never a
   deletion. The clock is schema v9: `Memory.last_recalled_at`, stamped
   by every recall (`recallpipe.go` → `TouchRecalled`, best-effort); the
   `legacy` realm is never flagged (nothing recalls it by design).
2. *contradictions* (the model, `DreamReader` — boot binds the
   distillation model, read per call): each focal entity's window (its
   oldest and newest records, ≤ `MaxRecords`) is read for pairs that
   disagree. A pair becomes a correction CANDIDATE — kind correction,
   confidence 0.5, tags `dream:correction` + `evidence:<a>` +
   `evidence:<b>`. Proposed, never applied (the lane never runs for a
   dream's own writes). The reply is decoded strictly with one corrective
   retry; a pair is proposed ONCE by evidence (`coveredPairs`), whatever
   the wording. A model that cannot answer never fails the dream.
3. *realm-wide X1* (no model): every first-hand record against every
   other of its kind and subject **that shares an entity** (or neither
   names one — `aboutTheSameThing`: near-verbatim text about two
   subjects is not one statement said twice), on fresh embeddings
   (≤ `DuplicateLimit`). A pair at or above `SemanticNearAbove` — the
   near-verbatim included — tags the newer record `merge-candidate` +
   `duplicate-of:<older>`. **The dream never merges or supersedes a
   first-hand record**; `POST /api/memory/proposals/{id}/decide` does,
   on the operator's decision. The passes run independently (the
   duplicate pass first — a flaky model never costs it); one that fails
   is said in the event and never fails the dream.

**The operator decides** (`proposals.go`): `ListProposals` (both kinds
with their evidence — only while both sides are active) and
`DecideProposal(id, apply)`. A correction applied supersedes the OLDER
of its two records (`driver.ApplyCorrection`: ended, named, confidence
0.9, `operator:applied`; it loses `dream:correction`, so the listing
never starves on decided rows); dismissed, forgotten. A merge candidate
applied is `MergeRecords(older, newer)` — and every other candidate
that named the folded record is re-pointed to the survivor; dismissed,
only the tags go (`driver.RemoveTags`). Both drivers refuse an unknown
or non-active row (`not_found` / `conflict`): a superseded record is
history, never re-superseded, and a retried merge never bumps twice.
Events `proposal_apply` / `proposal_dismiss` on the `operator` topic.

The stale rule's edges: `NeverRecalled` leaves already-flagged rows out
(the limit counts new flags, a pass never re-counts yesterday's) and
treats a NULL `source` as first-hand; `TouchRecalled` lifts the flag
from every record a recall returns — and `consolidated` with it.

**The flagged list** (`flagged.go`) is where a flag becomes a decision:
`ListFlagged` reads every flag's records over the operator's scopes and
files each under its first flag (stale, consolidated, merge_candidate,
correction — a record may carry several); `ForgetRecords` is the bulk
forget (each record's own event; an unknown id skipped and counted);
`UnflagRecords` is "Keep" — one keepable flag's tags removed, the record
untouched (a correction is applied or dismissed as a proposal, never
kept). The count rides the health answer (the Memory view's request
budget forbids a read of its own). `TestConsolidatedFlagIsRaisedForRedundantEvidenceOnly`
pins the flag on the fake and the real engine — raised for the two
records behind a shared edge, never for a sole witness or a record that
backs nothing, lifted by a recall, and the edge keeping its remaining
evidence after a delete.

**Not yet built**: *Resolve* (alias collisions, retype suggestions,
clusters of `other`), "five mentions → one preference", the self-model —
all proposal-only.

Engine notes the passes taught (`internal/ladybug/recall_clock.go`): a
record written without tags stores `tags` NULL and `NOT $tag IN NULL` is
NULL (the tag write handles the NULL list); the engine takes no list
comprehension in a `CASE` (untag: read, filter in Go, SET once); an
empty entity union is never bound (`MergeRecords` writes `entities` only
when it grows); never name a Cypher parameter `$when` — the lexer reads
`when` as the CASE keyword.

## Candidates and cited assertions (B10, X4)

An INFERRED edge is recorded (`BasisConfidence(inferred)` = 0.5) instead
of discarded: its ledger unit is inferred-only, so every read marks it
`Candidate` (`FillRelationshipSummary`, derived — no column); `About`
hides candidates unless `IncludeCandidates`, `Paths` never steps on one,
the graph lane never hops through one — until a stated or implied
contribution from another session corroborates it, when it becomes a fact
with both sessions behind it. `knowledge_connect` takes
`evidence_record_ids` (X4): a cited edge is `stated` at 0.9, an uncited
one stays `agent_assertion` at 0.6; a dangling id is an `invalid_input`
refusal before anything is written.

## The graph question (Q1 — `paths.go`)

`Paths(ctx, from, to, maxHops, scopes)` answers "how is X connected to Y":
a breadth-first search over the neighbourhood reads, FOLLOWING edge
direction (a path never leaves through an edge that points at its head —
the first draft did, and the conformance fixture caught it), bounded at 4
hops, 64 paths and 256 nodes (past either the answer is `truncated`,
never silently cut), shortest first, within the caller's realms. Either
endpoint may be a name, an alias or an id; an unknown one — or a private
one outside the realms — is not-found. `POST /api/knowledge/graph/paths`
exposes it (the browser reads every realm). No graph-algorithm extension
is needed at this scale.

## The browse reads (memory-browse)

`browse.go` is the operator's read surface — the agent's reads, minus what
an operator must never see by accident, all BELOW `Dispatch` (no tool
event, no agent provenance; the producer embeds the query itself):
`BrowseRecall` (the tool's recall minus the resource-index kinds, dropped
after ranking), `BrowseHistory` (the revision chain walked both ways
through `supersedes`/`superseded_by`, bounded at 20 with `truncated`, a
reserved anchor reads as unknown), `BrowseAbout` (the dossier minus the
resource kinds). The server consumes them through a narrow `AlayaReader`
bound in `cmd/zbotd` (`alaya_reader.go`); the routes follow the GET policy
of every other read (memory-browse-exposed; `no-store` always).

## The embedding producer (memory-recall-embeddings)

- **Two artifacts under the home, fetched once by `zbotd --setup`** (the
  CLI's `zbot daemon setup` runs it as a child; the daemon itself never
  downloads): the ONNX Runtime library (`ort.go`: Microsoft's official
  NuGet package, ≈112 MB for every platform, digest-pinned; extracted to
  `<home>/data/cache/onnxruntime/<ORTVersion>/<os>-<arch>/`) and the model
  (`embed.go`: Hugging Face `BAAI/bge-small-en-v1.5` — its raw ONNX
  export saved as fastembed's `model_optimized.onnx` plus the four
  tokenizer/config files, each digest-pinned; fastembed-go's own
  downloader points at a bucket that no longer serves the models).
  `UseORTLibrary(home)` points the runtime at the provisioned library
  before any embedder is built.
- **A cache is warm only when complete** (`EmbedModelCacheWarm`: every
  file fastembed OPENS, non-empty — `model_optimized.onnx`,
  `tokenizer.json`, `config.json`, `tokenizer_config.json`,
  `special_tokens_map.json`), and `FetchModel` stages into the cache,
  verifies each digest, smoke-embeds through the staged copy, and only
  then moves the artifact into place. A corrupt or partial artifact is
  `init_failed`/cold in health, never a false `on`.
- **The worker drains**: the first batch at start, consecutive batches
  while full (≤ 64 ticks), then the 30 s cadence; a batch the model
  rejects is embedded one by one so one poison record never stalls the
  rest. `Close` stops the worker and WAITS for a batch in flight (the
  driver stays open under it); the embedder's MODEL is deliberately not
  closed at shutdown — a recall's `EmbedQuery` may be in flight and the
  runtime's `DestroyEnvironment` unloads the library under live sessions
  (process exit reclaims it).
- **Two defects the real model exposed, fixed at the source**: the
  LadybugDB vector index returns rows in INSERTION order with correct
  distances — the lane had ranked by insertion since it was built (the
  real cause of F-30); and MMR replaced the fused relevance with the raw
  cosine on a different scale — it now uses the normalized fused score
  as relevance and the embeddings only for diversity.

**A record's content must be valid UTF-8, and truncation is by RUNE**
(`PlanBriefing`): the first live dream truncated a briefing line with a
BYTE slice (`line[:217]`), splitting a multi-byte character, and
sugarme/tokenizer's normalizer PANICKED ("slice bounds out of range" in
`RangeOriginal`) on the broken tail — twice, taking the daemon down. The
panic fires inside fastembed's `EncodeBatch` goroutine (it spawns one per
input, even for a single text), so NO caller can recover it; the only
guard is to never hand the tokenizer a broken string. Every content the
memory layer writes from a model or a truncation is therefore cut on a
rune boundary. (`embedMu`/`embedBatch` in `embed.go` serialize the
embedder and recover what can be recovered — a belt, not the fix; the
first diagnosis, a tokenizer race, was wrong, and the reproduction proved
it: a realm's live briefings embed in sequence once the cut is by rune.)

## Engine extensions

FTS + VECTOR extensions load at Open from `third_party/ladybug-ext`
(vendored by `task setup:alaya`; pre-dlopened deterministically — the
daemon never downloads at runtime). ALGO stays for the graph-accuracy
change. Launch note (since 04): the vendored dir resolves beside the
driver module via `go list -m` from the cwd — a module that carries the
replace (the daemon's, the product's) finds it; a binary shipped
elsewhere relies on `~/.lbdb/extension/<version>/` (task setup:alaya) or
`alaya.extension_dir` in config, which the composition root wires
(daemon/boot/mount.go).

## Composition

`cmd/zbotd` opens alaya at startup per the `alaya:` config section
(local provider → LadybugDB at `<data-dir>/alaya/`). Consumers
(distillation job, briefing middleware, embedding producer) attach in
later changes.

## Testing

`go test ./alaya/` runs the suite against an in-memory fake driver;
`ALAYA_DRIVER=ladybug go test ./alaya/` runs the SAME suite plus the
E2E suite (restart persistence, concurrency, data-dir isolation,
dimension mismatch, sparse pagination) against the real LadybugDB
driver. Both must pass.
