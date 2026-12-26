# Design: distill-relations (revised after G1)

## Context (what the code does today)

- `kg.go Connect`: `resolveOrCreate` creates an `other` entity on a name
  miss — also for an `ent_…` id that does not resolve; endpoints are
  created sequentially BEFORE the edge (a later failure can orphan one);
  any snake_case verb; `(from,to,type)` repeats converge confidence with
  no deduplication; only the creation keeps provenance; `Dispatch` emits
  only the edge id.
- `apply.go` relationships: `endpointID` resolves ANY stored entity first
  (the store-wide bypass of "declared entities of this extraction"), then
  the pending map, which indexes NAMES only; the Ladybug alias lookup is
  `LIMIT 1` (an ambiguous alias resolves arbitrarily); the batch writes
  edges with `baseConfidence`; skipped edges are reported.
- `ontology_proposals.go`: `kind: relation` is refused at the boundary;
  `fallbackForLocked` reads the STORE, not the overlay; a retired requested
  key can still receive a parent fallback; the correction receives ONE
  untyped label list for both kinds.
- `distiller/extract.go`: observations are capped at 20 and invalid entries
  compacted — a raw index into the output can silently shift.
- `memory.go prepareObservationWith`: an identical replay returns `Merged`
  with a NIL operation (no write) — the record still resolves.
- Storage v5: `Relates(id, type, confidence, source, session_id,
  execution_id, agent_id, created_at)`; no contribution ledger; no
  secondary index proven beyond the primary keys.

## The design

### 1. Relation types through the existing proposal loop (D-R1)

`evaluateProposal` accepts `kind: relation` with the entity rules: the
parent must be an accepted RELATION type (a root or an accepted child);
votes match name + parent + definition; the third DISTINCT session
promotes; caps are shared; retire/re-accept is kind-scoped with the
ancestor and collision checks. The registry writer is the same one
(Ladybug keys votes by `kind:key` + session; `OntologyAncestors` walks
within the kind). `RenderSnapshot` lists accepted relation keys WITH their
definitions and pending relation proposals with theirs, so the model
reuses, re-votes verbatim, or proposes.

**Pending, retired, undeclared — three distinct verdicts at the gate**
(D-R2a). The sequence in `prepareDistillationLocked`, stated once: (1)
`applyProposalsLocked` runs read-only as today and its result — the
`registryOverlay` AND the proposal verdicts — is RETAINED; (2) a KINDED
preflight collects BOTH label sets (entity types and verbs) over the whole
extraction before the entity/upsert loop can return anything (today the
overlay is discarded and the entity check returns first); (3) only then
the loops run. Verdicts: a relationship typed with a relation type that is
PENDING is usable ONLY when its matching proposal (name + parent +
definition) is in the CURRENT extraction — then the edge is written under
the pending type's verified accepted parent (through `registryOverlay`,
the entity path's resolver), the contribution recording `requested_type`;
a CROSSING promotion (this batch's third vote) uses the promoted key
itself; a RETIRED key is refused ("retired — the user can accept it
again") and never reaches the parent fallback; an UNDECLARED or RETIRED
key joins the correction's kinded list (see the failure semantics below).
Inside both drivers the relationship write rechecks the effective key
against the live registry after `b.Accepts` and before the marker (a type
retired between preparation and commit fails the batch).

**Retired-verb failure semantics** (D-R2b): the first output's retired
verb enters the ONE kinded correction ("retired — the user can accept it
again" with the accepted relation types); the corrected output decides —
if it drops the edge (or retypes it), the batch COMMITS with its valid
observations and the outcome reports the dropped edge; if it repeats the
retired verb, the attempt FAILS by name (the same branch as an unresolved
entity label) and nothing is written. Fixtures assert both.
Legacy labels stay retired: no seeded proposals, no manufactured votes.

### 2. The write gate (D-R2)

- `Connect` (agent): the verb resolves through `ResolveOntologyType(kind
  relation)` — key, name or alias, accepted only — else a typed
  `InvalidInput` listing the accepted relation types; an `ent_…` that does
  not resolve is a dangling-reference error (never a new entity named by an
  id); a NAME miss creates the endpoint under `other` (compatibility).
  **One transaction** (D-R5): a standalone DRIVER operation
  (`ConnectObserved`) owns its own `withTx` and uses only transaction-local
  helpers for the verb validation, the endpoint resolution/creation, the
  edge, the identity check, the confidence update and the contribution —
  `s.store` is never touched outside it (today `resolveOrCreate` uses
  `s.store` directly). A later failure orphans nothing; one
  `AlayaToolInvoked` per call, emitted AFTER commit or rollback, whose
  affected ids are the edge and the newly committed endpoint ids (a
  failure reports none); the tool result carries the endpoint ids/names
  and, on refusal, the accepted choices. The `confidence` argument is
  IGNORED (host policy by basis) and documented so.
- The distiller: the kinded correction names both lists once; unresolved →
  the attempt fails by name. A frequent retired verb on the operator's
  graph therefore fails those sessions visibly until the operator re-accepts
  the label (D-R11) — the card shows retired labels in use.

### 3. Declared-only endpoints with an ambiguity-safe resolver (D-R3)

Two passes at preparation. Pass 1 — the DECLARATION resolver: every
declared entity resolves into a batch-local index `id → {names, aliases}`;
for each declaration spelling the resolver collects the DISTINCT stored
claimants (canonical name first, then aliases across ALL rows — today the
canonical-name hit returns before aliases are checked and the alias lookup
is `LIMIT 1`) plus the batch's new declarations; a spelling with two or
more claimant ids REFUSES the batch even when only one of them is
declared, as do two declarations that resolve to one id (an extraction
defect, named); omitted ids are subtracted under every spelling. Pass 2 —
relationship endpoints resolve against that index ONLY (never the store):
the store-wide bypass goes, and an alias of a NEW declaration resolves
through the overlay. The resolved ids are carried into the upserts (no
second resolution). A self-loop after resolution is skipped (as today).
Fixture: a declared canonical name that is another stored row's alias. Regression: the bypass case (an existing,
undeclared entity as endpoint), a new alias colliding with another
declaration, an omitted existing entity referenced by id.

### 4. Evidence (D-R4) — slots, not positions

The extraction's `relationships[i].evidence_observations` are ORIGINAL
zero-based slots into the model's `observations` array. The parser
preserves the slots: capped (beyond 20) and invalid entries stay as
UNUSABLE placeholders instead of being compacted away. At preparation
(observations are prepared in step 4, relationships in step 5) each cited
slot maps to an active record id only when that observation's outcome in
THIS batch is `created`, `merged` or `ignored_duplicate` (the record is
active and known); a slot that is capped, invalid, omitted, or
`ignored_superseded` is not support. A `stated` or `implied` edge needs at
least one valid slot; `inferred` edges are not written — reported as
candidates. The host cannot prove entailment: the statement must assert
the predicate; the fixtures adjudicate it.

### 5. The contribution ledger (D-R5; schema v6)

`RelationshipContribution(id STRING PRIMARY KEY, rel_id, source,
session_id, execution_id, agent_id, record_ids STRING[], basis,
requested_type, asserted_from, asserted_to, created_at)` — the asserted
direction is kept on the unit. **Identity**: a distilled unit is
`distiller:<sha(rel_id | session)>` — one per edge per session, whatever
the basis or the record ids of its citations; same-batch citations fold
into ONE unit with a deterministic basis rule (the strongest: `stated` >
`implied`); a unit's `record_ids` are the union of its citations. An agent
unit is `agent:<sha(rel_id | execution_id)>` when the host supplies an
execution; without one each call records ONE non-deduplicated unit and the
edge's confidence does NOT increase (honest: no execution, no
corroboration).
**Order inside the transaction**: write the edge, look up the unit's
identity, and ONLY a new unit converges (`ConvergeConfidence` raises on
every call — the check comes first). The first unit initializes the edge's
confidence by basis (`stated` 0.9, `implied` 0.7, `agent_assertion` 0.6).

**The edge's summary (derived by query, never counted in Go)**:
`support` = distinct non-empty session ids over the contributions ∪ the
creating provenance's session (a legacy edge: 1 when its provenance names a
session, else 0); `basis` = the mix over contributions, plus
`unrecorded: 1` for a legacy edge with no contribution;
`first_supported_at`/`last_supported_at` over the contributions' and the
edge's timestamps; `type_status` ∈ `accepted | proposed | retired |
unregistered` (the last for a stored label the registry never took — the
v5 migration's rule). Legacy edges gain NO contributions ("evidence not
recorded"); supporting records that are superseded are labelled
`historical` in the detail.

**DDL on the pinned driver — PROVEN (probe, 2026-11-30)**: a node table
with a derived string primary key works and `IF NOT EXISTS` re-runs are
idempotent; a duplicate primary key is a RUNTIME error (uniqueness
enforced); `record_ids STRING[]` round-trips; there is NO secondary index
(`CREATE INDEX … ON` and the Kùzu form are both refused) — the lookup is
the bounded scan `MATCH (c:RelationshipContribution {rel_id: $id}) RETURN
… ORDER BY created_at DESC, id LIMIT n+1`; and a relationship table
cannot be matched as a node pattern — the contribution write is
`MATCH ()-[r:Relates {id: $rel}]->() CREATE (c:RelationshipContribution
{…})`, so a missing edge is a silent no-op that the read-back count
detects (an orphan is impossible; the count must equal the intended
writes). The detail's contributions are bounded (`limit` 1–100, default
20, newest first — ties broken by contribution id — `truncated`); the
hydrated `records` are the first 50 DISTINCT record ids in page order
(each contribution's ids sorted); the rest stay ids.

**Status mapping** (exact): `type_status` comes from the registry by the
STORED key regardless of status — registered legacy-retired → `retired`;
an absent row → `unregistered` with an empty definition; the requested
type of a contribution is shown separately from the stored edge's status.

### 6. Direction (D-R6, reduced)

No symmetry, no inverses, no transitivity in this slice: the stored edge
keeps the asserted direction; the contribution records the asserted
endpoints; the inspector presents the stored direction. Symmetry is a
follow-up with its own migration question (a legacy reverse edge beside a
new symmetric one).

### 7. Contract 0.6.0 (D-R7)

- `GET /api/knowledge/relationships/{id}?limit=` → `RelationshipDetail`:
  `relationship` (the v5 fields + `support`, `basis` (an object of
  counts incl. `unrecorded`), `first_supported_at`, `last_supported_at`,
  `type_definition`, `type_status`), `contributions[]` (each: `id`,
  provenance, `basis`, `requested_type`, `asserted_from`, `asserted_to`,
  `record_ids`, `records[]` (hydrated, with `status`), `created_at`),
  `truncated`. Unknown id → 404. `/api/knowledge/relationships` joins
  `browsePrefixes` (no-store on every response, Host rejection included).
- The dossier's `neighborhood.relationships[]` carry the summary — filled
  by ONE batched query over the returned edge ids (never per edge).
- `knowledge_schema` already returns relation definitions; the tool DTO
  `DistillationExtraction.relationships` gains the two fields (no HTTP
  schema — the distiller's contract is the prompt).

### 8. The UI — the relationship inspector (D-R8)

- Neighbour rows carry their relationships as **chips** (`verb →/←`,
  `aria-pressed` on the selected one); → on a focused row moves focus to
  its chips, Enter opens the inspector, Escape returns to the row; a rapid
  re-selection cancels the stale detail request (the pane's latest guard).
- The **inspector** (a region below the drawing; the right column on wide
  viewports): the verb with its definition and a status badge —
  `accepted`; `retired — in use, cannot assign` with a link to the
  Knowledge types card THROUGH AN APP CALLBACK (never a cross-feature
  import); `proposed — requested X, recorded under Y`; `unregistered`;
  the basis mix as text, `support: N sessions`, first/last support, and
  the contributions (provenance with "Open session" when resolvable — the
  existing callback; the records as compact cards with their status;
  `requested_type` when it differs). A legacy edge: "evidence not
  recorded" with its single provenance; never a support count above 1.
- Announcements: a SHORT persistent status element under the inspector's
  heading (`role="status"`) says "Loading the relationship…", the error,
  or "Selected: pnpm uses Acme" — the inspector body is NOT a live region.
- The Knowledge types card: no change in this slice (symmetry deferred).
  The Work tab: a `knowledge_connect` step shows the verb, the created
  endpoints and a refusal's accepted list from the tool result.

### 9. The harness (D-R9) — frozen BEFORE the prompts change

`backend/distiller/testdata/relation-governance.json`: hand-adjudicated
extractions with the EXPECTED committed edges and evidence record ids —
including positive controls (a well-evidenced `stated` edge) and
malformed AFFIRMATIVE inputs (an edge citing a co-mention, a hole before a
valid observation, index 20, a superseded citation, a retired verb, a
pending verb with and without its proposal, a dangling id, a self-loop, a
new alias colliding with another declaration, an omitted entity referenced
by id) and the adversarial semantics set (negation, quotation,
hypothetical, a plan, a correction — the expected edges EMPTY or the basis
right). The gate distinguishes STRUCTURAL rejections (the host proves
them: counts and ids equal the expectation) from SEMANTIC judgments (the
host cannot; the fixtures adjudicate). Replayed through the fake driver in
the budgeted suite; the TRANSACTIONAL cases (rollback across edge +
contribution + marker; the ledger replay — the same batch applied TWICE at
the DRIVER level, below the terminal marker — and the migration) under
`ALAYA_DRIVER=ladybug` in the existing real-driver task, never in the
budget. Metrics printed: triple precision/recall on the frozen set with
tiny-set counts.

### 10. Migration v5 → v6 on a copy first (D-R10)

The clone proof (`TestOntologyOperatorCopy`'s successor): every
relationship's id, endpoints, type, confidence and provenance identical;
every entity's precise type identical; contributions **0**; reopen twice;
the DDL re-run is a no-op. The synthetic v5-shape fixture too.

## Decisions

- **D-R1** Relation types via the existing proposal loop; pending
  occurrences under the accepted parent with `requested_type`; no
  relabelling; legacy labels stay retired.
- **D-R2** The write gate: accepted keys/names/aliases only (typed refusal
  with the accepted list); `ent_` miss = dangling error; name miss creates
  (compat) and is reported; the kinded correction; revalidation after the
  batch's promotions.
- **D-R2a** Pending, retired and undeclared are three verdicts; a pending
  type is usable only with its matching proposal in the current
  extraction; a retired key never falls back.
- **D-R3** Declared-only endpoints by a two-pass, ambiguity-safe
  declaration resolver; ambiguity refuses the batch.
- **D-R4** Evidence by preserved slots; valid only when the cited
  observation is created/merged/duplicate in this batch; `inferred` edges
  are candidates.
- **D-R5** The ledger: distilled units keyed by edge + session, agent
  units by edge + execution (none without one); the identity check before
  convergence; one transaction for Connect's endpoints + edge + unit.
- **D-R6** No symmetry, inverses or transitivity in this slice.
- **D-R7** Contract-first: the detail endpoint with bounded contributions
  and hydrated records, the status enum incl. `unregistered`, the basis
  mix incl. `unrecorded`; batched dossier summaries.
- **D-R8** The inspector with the status badge, the app-callback links, the
  short status element, cancelled stale requests, keyboard parity.
- **D-R9** Fixtures frozen first; structural vs semantic; real-driver
  cases in the real-driver task.
- **D-R10** Migration v6 proven on a clone; DDL proven first.
- **D-R11** The operator's retired labels in use: visible on the card (in
  use, cannot assign) with the re-accept path; no manufactured proposals.

## Budget (D-R12)

Today 29.7–29.9 s of 32 warm. This slice adds one table, one transaction
write and the summary query. Plan: warm per-package timings before/after
(`task budget:backend`); the real-driver cases out of the budgeted suite;
the conformance daemon and seed REUSED (no second fixture); the dossier
summaries batched; the governance fixtures on the fake driver. If the
suite exceeds 32 s, the measured regression is removed BEFORE G2 —
candidates: the conformance fixture's seed step (one process) and the
Playwright additions are outside the Go budget; inside it, the relation
fixtures' transactional cases go to the real-driver task.
