# Proposal: knowledge-ontology

## Why

The knowledge graph is semantically flat. Entity types are a closed
7-value enum in Go (`internal/domain/memory.go` `EntityType`); the distiller
collapses everything else to `other` (`distiller.go` `mapEntityType`);
relationship types are free snake_case with a suggested list in the prompt
and no definitions, parents or semantics. The graph cannot grow a
vocabulary the way the user's world does — a `database`, an `editor`, a
`cli` all become `tool` (or `other`), and nothing can tell the user what a
type means or where it came from. Operator direction (2026-11-30): a
dynamic, auto-grown ontology and taxonomy — **clean and explainable** —
built with two research passes (`research-prior-art.md`, gpt-6.1-sol;
`research-design-draft.md`, gpt-6.2-sol), slice 2 of the memory-recall
plan.

## What Changes

- **The ontology becomes data.** A registry in the same LadybugDB (schema
  v5): `OntologyType` rows — `kind` (entity | relation), an immutable
  snake_case `key`, a canonical `name`, a one-sentence `definition`,
  `aliases`, a single `parent_key`, a `status` (proposed | accepted |
  retired), origin and last-decision provenance — and `TypeProposal` rows
  (one per type per session: the evidence). The seven entity roots and the
  prompt's ten relation types are the seed; every type name already stored
  on the operator's entities and relationships is registered verbatim as a
  legacy entry. No row is rewritten; no DDL per learned type.
- **The distiller grows it under rules.** The prompt receives the
  registry (accepted types with definitions and parents, plus pending
  proposals) and may REUSE a type or PROPOSE — a fourth array,
  `proposed_types`, at most 3 per session. Server-side validation:
  snake_case names, bounded lengths, an accepted same-kind parent, no
  cycles, depth ≤ 3 below a root, unique names and aliases within a kind,
  caps (128 accepted, 64 pending). An undeclared type fails the attempt
  with its name in the error — the silent collapse to `other` ends.
- **Promotion is evidence, not authority.** A proposal is one vote per
  session; the third distinct session proposing the same type under the
  same parent accepts it automatically; the user can accept earlier. Until
  then entities carry the accepted parent. `other` stays a deliberate
  "unclassified" root.
- **Entities carry the precise type and its root.** `Entity.type` stays
  the coarse seed root (non-breaking); `Entity.ontology_type` holds the
  precise registry key (the tool DTO and the driver rows — no HTTP
  endpoint returns `Entity`); type filters in search match a type or any
  of its accepted descendants.
- **The session's writes become atomic** — the spec's requirement the
  current worker does not meet: one LadybugDB transaction for the
  registry votes, entities, observations, relationships and the success
  marker, through one trusted `ApplyDistillation` seam.
- **Explainability surfaces.** An eighth agent tool, `knowledge_schema`
  (read-only: types with definitions, parents, status, support, usage);
  `GET /api/knowledge/types` (+ detail with the proposing sessions) and
  `PATCH /api/knowledge/types/{id}` with an expected revision — accept or
  retire (rename is slice 3's; contract 0.3.0 → 0.4.0); a "Knowledge
  types" card in Settings → Advanced with both actions, their
  confirmation, the quota usage and each type's evidence.
- **An offline governance check**: frozen synthetic extractions (a
  paraphrase pair, a retry duplicate, a synonym, an invalid proposal, an
  undeclared type) replayed through validation and promotion without an
  LLM; invariants asserted; and the migration proven on a copy of the
  operator's database before the daemon touches it.

## Capabilities

- `alaya` — the registry and schema v5; operator decisions.
- `alaya-contracts` — the entity's type and root; the ontology objects.
- `alaya-distillation` — the extraction contract, the mapping, atomic
  writes, promotion.
- `alaya-tools`, `alaya-binding` — the eighth tool; connect's and
  search's new rules.
- `api-contract`, `settings-shell` — the types surface and its card.

## Impact

- Code: `backend/alaya` (registry store, validation, promotion, the
  transactional apply, the tool), `backend/alaya/internal/ladybug`
  (schema v5, the tables, the migration), `backend/distiller` (the prompt
  contract, the apply seam), `backend/internal/domain` (`EntityType` →
  keys + roots), the server handlers, the generated clients, the web card.
- Data: schema v5 adds two tables and registers existing names; the
  operator's 1,049 records / 83 entities / 69 relationships are not
  rewritten (proven on a copy first).
- Deferred to slice 3 (`distill-relations`): strict endpoint resolution
  for the distiller's connects, `Mentions` edges and one-hop traversal,
  relation domain/range hints, symmetric/inverse flags, merging types
  already in use, evidence and properties on relationships.
