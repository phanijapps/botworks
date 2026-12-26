# Design: knowledge-ontology

## Context

The extraction contract is three arrays (`distiller/prompt.go:9–23`);
`mapEntityType` collapses unknown types to `other` (`distiller.go:319–338`);
`UpsertEntity` validates against the closed enum (`kg.go:177–187`,
`domain/memory.go:91–116`); relationships take any snake_case
(`kg.go:171–187`). The worker writes observations, then entities, then
relationships, then the marker as separate calls (`distiller.go:211–249`)
— not the one transaction the spec requires. The LadybugDB schema is at
v4 with guarded steps in `initSchema` (`db.go:143–231`, `legacy_meta.go`).
The operator's graph: 83 entities, 69 relationships, 1,049 records.

Two research passes shaped this design (kept in the change):
`research-prior-art.md` — ontology-as-data, stable ids with definitions,
propose → verify → promote, three-session eligibility, a shallow
single-parent taxonomy, conservative aliases, soft relation signatures,
retrieval-grounded evaluation; `research-design-draft.md` — the v5 step,
the fourth array, validation rules and caps, the atomic apply, the
surfaces.

## Goals

- A vocabulary that grows from use and can be read by a person: every
  type has a definition, a parent, a status, and a history of who
  proposed or decided what.
- Nothing silent: no collapse to `other`, no DDL churn, no autonomous
  restructuring, no fuzzy merges.
- Small: the registry, the extraction rules, the atomic apply, the
  surfaces — and nothing from slice 3.

## Non-Goals (slice 3, `distill-relations`)

Strict endpoint resolution for the distiller's connects (the agent tool
keeps create-on-miss); `Mentions` edges and one-hop traversal; relation
domain/range hints, symmetric/inverse flags; merging types already used
by the graph; evidence and properties on relationships; a taxonomy
editor; bulk reclassification; reasoners or embeddings over the
registry.

## Decisions (taken as recommended — operator: "let us go to next phase;
clean code, explainable is important", 2026-11-30)

- **D-O1 Ontology as data, in the same database.** One
  `OntologyType` node table and one `TypeProposal` node table (schema v5),
  never a table per learned type. A type: `id` ("kind:key" — the storage
  identity and the route id; an entity type and a relation type may share
  a name, G1 P1-2), `kind` (entity | relation), `key` (immutable
  snake_case, unique within the kind), `name` (canonical, editable),
  `definition`, `aliases`, `parent_key` (nullable), `status` (proposed |
  accepted | retired), `origin` (seed | legacy | proposal | user),
  decision provenance, `revision`. A proposal: `type_id`, `session_id`,
  `definition`, `parent_key`, `valid`, `reason`, provenance, `created_at`
  — the evidence; support and usage are derived by query, never counted
  incrementally (retries cannot inflate them).
- **D-O2 Keys, roots and the seed.** The key never changes (renames keep
  it; the old name becomes an alias). The seed: the seven entity roots
  (`person`, `project`, `tool`, `organization`, `place`, `concept`,
  `other`) and the ten relation roots (`member_of`, `author_of`,
  `located_in`, `part_of`, `uses`, `created`, `prefers`, `works_on`,
  `owns`, `related_to`), each with a one-sentence definition and the
  aliases the prompt already collapses (`org`, `location`). `other` is a
  deliberate "unclassified" root, not a dumping ground.
- **D-O3 Legacy names are registered, never rewritten.** At
  v5, every distinct type string on existing entities and relationships
  is registered VERBATIM as a readable, NON-ASSIGNABLE entry — status
  retired, origin legacy, a review definition ("accept it, or leave it
  retired"), with usage (G1 P1-1: frequency is not evidence that a
  one-off predicate is valid, and no votes are manufactured). An entity
  name goes under `other` so it has a root; a relation name is a root of
  its own; a string that is not a valid key stays on its row, out of the
  registry. Rows keep their strings. The proof on a copy of the
  operator's database reports counts by raw label and category, compares
  sorted field digests before and after, reopens twice, and checks the
  one field the migration writes (`ontology_type` = the root on every
  entity). An intermediate build's table shape (keyed by `key`) is
  detected at open and recreated — those tables held no user data.
- **D-O4 The wire carries the precise type and its root.** `Entity.type`
  STAYS the coarse root — the seven values, unchanged and non-breaking
  (G1 P1-2) — and a new `ontology_type` carries the precise registry key
  (a storage column added at v5 and backfilled from the root; empty reads
  as the root). Search filters: `type` by root, `ontology_type` by the
  type or any descendant; every entity read carries both. Refinement is
  narrow (G1 P1-4): on a fresh explicit mention, an entity whose precise
  type is an ACCEPTED ANCESTOR of the named accepted type moves to it —
  never a sibling, never bulk.
- **D-O5 The extraction contract: reuse or propose.** The server
  appends an AUTHORITATIVE output contract and a registry snapshot
  (accepted types by kind with definitions and parents, pending proposals
  with their definitions) to BOTH prompt paths — the default and an
  override (an older override's "exactly three fields" is superseded).
  The model returns `proposed_types: [{kind, name, definition, parent}]`
  — at most 3 per session in total — and may use an accepted name/alias
  as a type, or one of its own valid proposals as a REFERENCE: a pending
  proposal's entities carry its accepted parent until promotion (D-O7);
  the threshold-crossing batch may assign the new type. On an undeclared
  label the distiller runs ONE correction completion within the same
  counted attempt, naming the invalid labels and the valid choices; if
  still unresolved the attempt fails naming them — never a guess, never
  `other` (G1 P1-3). A refused proposal's dependents use a mechanically
  verified accepted ancestor of the parent it named, else are omitted
  and reported. An omitted array reads as empty.
- **D-O6 Validation is deterministic and runs before any write.** Names:
  trimmed, lowercased, ASCII snake_case, ≤ 48 chars; definitions ≤ 240
  chars. A proposal's parent must be an accepted type of the same kind;
  the hierarchy is single-parent, acyclic, depth ≤ 3 below a root. Names
  and aliases are unique within a kind across all statuses. Caps: 128
  accepted and 64 pending types across both kinds; at capacity a valid
  proposal is recorded but the entity uses the parent, and the outcome
  says so. Reseeding, reparenting and merging are user-only.
- **D-O7 Promotion by evidence.** A proposal counts as one vote
  per distinct session ONLY when the normalized name, the parent AND the
  definition match (the prompt asks the model to reuse a pending
  definition verbatim; G1 P1-4); conflicting parent or definition is
  visible for review and does not count. The third matching vote accepts
  the type automatically — and the crossing batch assigns the promoted
  type to its own entities (the driver applies the accepted types before
  the entity upserts; G2 P1-2); the user's accept is immediate after
  validation. Refused evidence is persisted with its raw candidate,
  reason and a nullable registry reference — distinct from a valid vote.
  No retroactive retyping; refinement follows D-O4 — and an entity whose
  stored precise type is retired keeps it on a later mention (the
  mention never re-types; a fresh narrowing needs an accepted
  ancestor → descendant). Retire blocks new assignments and keeps
  historical reads; seed roots cannot be retired; a type with live
  children cannot be retired. Accept applies to a proposal and to a
  retired name the operator has reviewed (the legacy sentence promises
  it; G2 P2 docs).
- **D-O8 Relations in this slice.** Relation types live in the same
  registry with the same identity and the same read surfaces; the ten
  roots are seeded and every stored relation label is registered as
  legacy (D-O3) so the user can SEE the vocabulary the distiller has
  been using. Relation proposals and the relation write gate move to
  slice 3 (G1 P2-8): `knowledge_connect` is unchanged in this slice, and
  a `kind: relation` proposal is REFUSED at the service boundary with a
  named reason (recorded as evidence) — the prompt says so and the policy
  agrees (G2 P1-3).
- **D-O9 One transaction per session.** A transaction-scoped
  storage path over the driver's locked helpers (G1 P1-5): the service
  takes `s.mu` once, revalidates the live registry state and the success
  marker INSIDE the transaction, and writes in order — the votes, the
  entity upserts (typed against the registry — every assignment, new rows
  too, rechecked AFTER the batch's own promotions, so a batch prepared
  before a retirement is refused at commit; mentions resolvable since
  entities precede observations), the observations (prepared and
  persisted through the same transaction; `ApplyObservations` is not
  nested), the relationships, the success marker through a locked
  write — then commits. Never the public seams inside the transaction
  (they relock); preparation reads the marker through the driver-locking
  `Distilled` (the transaction rechecks through `DistilledLocked`). `s.mu` is held through preparation AND the driver
  commit; the event is published after the unlock — no operator decision
  can move the registry between a batch's preparation and its commit
  (G2 P1-2). Observability: ONE logical `ApplyDistillation` operation,
  one best-effort outcome event after commit or rollback (its
  `affected_ids` are the committed record and entity ids plus the
  relationship type labels), no per-suboperation events; agent dispatch
  stays one event per call. Any failure rolls back everything and leaves
  the session retryable. Marker rule (G2 P1-1): success and dead-letter
  are terminal; a failed-attempt marker (`attempts > 0`, not dead) is
  retryable and is REPLACED by the success on commit — a malformed first
  response followed by a valid second one commits. Every refused, capped,
  omitted or skipped item (a relationship with an undeclared, malformed
  or self endpoint is skipped and reported; a fourth proposal is
  reported as excess) reaches the outcome's `Proposals` lines and the
  worker's log (G2 P1-4/P1-5). The proposal cap is enforced at ONE
  boundary — the service: every proposal beyond the third is refused by
  name with no vote written and its dependents omitted and reported (the
  distiller passes the whole array through; the count is of distinct
  entries refused). An omitted entity that already exists keeps its row
  but receives no link from the batch — its mentions and relationships
  are dropped and reported, under ANY spelling (the gate is the resolved
  id; G2b, G2c).
- **D-O10 Explainability surfaces.** The eighth tool
  `knowledge_schema` (read-only: `kind`, `status`, `limit`, `cursor`;
  returns id, key, name, definition, aliases, parent, status, support,
  usage, decided by/at) — the inventory becomes eight, closed. HTTP:
  `GET /api/knowledge/types` (filters kind/status; the page envelope),
  `GET /api/knowledge/types/{id}`, and `PATCH /api/knowledge/types/{id}`
  with `expected_revision` and one action — `accept` (a proposal, or a
  retired/legacy name after review — acceptance revalidates the registry
  the decision would create: every ancestor of a non-root accepted
  (`ancestor_not_accepted`), no key/name/alias collision with an accepted
  type of the same kind, normalized as the resolver does
  (`name_collision`; a verbatim legacy `org` cannot shadow the seed alias
  `org`); typed 409s in the contract (G2b, G2c)) or
  `retire` (rename moves to slice 3); the contract's summary and
  description say so, and document the 403 (`token_required`) on an
  exposed bind without a token (G2b). The server takes a narrow
  `OntologyService` interface injected from `cmd/zbotd` (the plugin
  boundary holds); the mutation guard is not authentication, so the
  decision follows the shutdown pattern: the `api_token` bearer when one
  is set. Typed 409 bodies (contract-first): `stale_revision` with
  `current_revision`, `protected_root`, `live_children`,
  `accepted_limit`. Settings → Advanced gets a "Knowledge types" card:
  the registry by kind and status with definitions, support and usage;
  accept and retire with a confirmation; a refusal shows its reason.
- **D-O12 Quotas (G1 P1-6).** At 128 accepted types: votes on a pending
  candidate are kept, admission (automatic or manual) is blocked with
  `accepted_limit`, and entities use the parent. At 64 pending: a new
  valid proposal's evidence is recorded WITHOUT a pending row
  (`pending_limit`), and its entities use the parent. Retirement frees
  capacity; a blocked candidate is NOT reconsidered automatically — the
  block is PERSISTED as a proposal row with `session_id =
  accepted_limit` (sticky: a later matching vote does not auto-promote;
  a count error refuses too); the card shows it (the detail's evidence
  lists it as "the registry") and the user decides (G2 P1-4). Quota
  usage is on the registry surface and in the card.
- **Typed writes resolve the reference first (G2c P1-5).** The service
  resolves an entity reference (id, name or alias) and hands the driver
  the row's id and canonical name (`EntityUpsert.ID`); the shared locked
  upsert looks that id up FIRST, then the normalized name — an upsert by
  an alias or an id bumps the row, never a duplicate under the
  reference's spelling.
- **D-O11 Evaluation and rollout.** Order (G1 P1-9): contract/codegen →
  the versioned migration and its copy proof → the registry and typed
  writes → the transaction seam with rollback tests → the distiller
  switch → `CONTRACT_CHANGE=1 task verify` → rollout (stop every daemon,
  copy the database aside, start the new daemon once). `ALAYA_MIGRATION_COPY`
  is an ABSOLUTE path to a stopped-daemon copy of the `alaya` directory
  with `db` and its sidecars; the test clones it again, raw-opens the
  clone for the baseline, migrates, reopens twice, compares records,
  entities, relationships, contributions and markers, and fails if the
  fixture, the extensions, the version or the embedding dimension is
  wrong. A database from a newer daemon is refused at open — the marker
  read from EVERY meta table that exists (a pre-rename database keeps it
  under its legacy name) BEFORE the legacy rename/carry, the DDL or any
  write: nothing is merged or dropped on a newer database (G2c P1-1); the
  HIGHEST marker refuses, and the migration step then follows the marker
  that SURVIVED the carry — a stale legacy marker never skips a required
  step (G2d P1-1); the
  proof's digest is full-field and mutation-sensitive, and the v4 fixture
  is the v4 SHAPE (registry tables and the column dropped). The 32 s
  budget holds: fake-driver policy tests, fake-model distiller tests,
  server handler tests and the governance fixtures run in it; the native
  migration fixtures and the real-driver rollback coverage under
  `ALAYA_DRIVER=ladybug`; the copy proof is opt-in. A frozen fixture set of synthetic extractions —
  a paraphrase pair of one session, a retry duplicate (same session id),
  a synonym proposal, an invalid proposal (unknown parent / a cycle /
  a bad name), an undeclared type use — replayed through the real
  validation and promotion with no LLM; invariants asserted after each:
  unique names/aliases, acyclic, depth ≤ 3, retry idempotency (one vote
  per session), acceptance at the third distinct session, immediate user
  accept, retire/refuse rules. Recall floors unchanged (no lane changes).

## Risks

- Model drift: the model proposes a type per session. Bounded by the cap
  (3), by votes, and by the registry snapshot in the prompt; the error
  on an undeclared type names it, so the retry can fix it. Dead-letters
  stay observable.
- A proposal that never reaches three sessions lingers pending. Shown in
  the card as pending with its support; the user accepts or ignores.
- The atomic apply changes the distiller's write path (used by the
  operator's running daemon). Proven with injected failures at every
  step of the transaction; the marker is written last, inside it.
- The v5 migration adds tables and rows only; the proof on a copy gates
  the rollout.

## Migration

1. Stop every daemon. Copy `~/.zbot/data/alaya` aside.
2. Start the new daemon once: v5 creates the tables, seeds
   the roots, registers the legacy names, reopens twice on the copy in
   the test first.
3. Nothing to edit by hand: prompts override files keep working (an
   omitted `proposed_types` reads as empty).

## Open Questions

- None blocking. The caps (3 / 128 / 64 / 3) are hypotheses to revisit
  after the registry has grown for a while — recorded as constants in
  one place.
