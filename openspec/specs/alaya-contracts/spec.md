# alaya-contracts Specification

## Purpose

The transfer objects and wire rules every alaya participant exchanges —
tools, the domain seam, storage providers, and future MCP adapters — so the
same shapes flow unchanged across in-process calls and process boundaries.

## Requirements

### Requirement: Memory record object

A memory record SHALL carry the fields below; optional-absent fields are
omitted, never null. `kind` is the closed enum `fact | preference |
correction | observation | procedure`; `subject` is an open string
naming who/what the record is about (default `user`); `confidence` is
in [0,1]; `status` is `active | superseded`. `mention_count` and
`last_confirmed_at` track re-confirmation for the evolution loop.

```json
{
  "id": "mem_01J8ZG3W2K...",
  "kind": "preference",
  "subject": "user",
  "content": "Prefers concise answers with code examples",
  "tags": ["communication"],
  "confidence": 0.9,
  "status": "active",
  "supersedes": "mem_01J8ZF...",
  "entities": ["ent_01J8ZG9..."],
  "provenance": { "source": "agent", "session_id": "s1", "execution_id": "e1", "agent_id": "root", "message_seq": 42 },
  "mention_count": 3,
  "last_confirmed_at": "2026-11-08T10:00:00Z",
  "created_at": "2026-11-08T10:00:00Z",
  "updated_at": "2026-11-08T10:00:00Z"
}
```

#### Scenario: Round-trip preserves all fields
- **WHEN** a record is written and then read back through any surface (tool, seam, provider)
- **THEN** every field above is present and unchanged, with optional-absent fields omitted rather than null

### Requirement: Provenance is host-stamped

The `provenance` object SHALL record `source` (`agent`, `user`, or
`distiller`), plus the session id, execution id, agent id, and message
sequence number available at write time. Callers SHALL NOT be able to
supply or alter provenance through any write surface; the host stamps it at
the boundary. Reads return provenance verbatim.

#### Scenario: Agent write cannot forge origin
- **WHEN** an agent-supplied write payload contains a `provenance` field
- **THEN** the field is rejected as unknown input and the stored provenance reflects the actual calling context

### Requirement: Evidence and confirmation semantics

The host SHALL stamp every accepted observation with a contribution
identity (source, session, execution, message sequence, subject, kind,
normalized content hash). Replaying an identical contribution SHALL be
idempotent: no confidence change, no new contribution; if the record it
created has since been superseded, the replay disposition is
`ignored_superseded`. The same content under a different subject or
kind is DISTINCT evidence. A distinct contribution matching an active
record SHALL advance `mention_count` and `last_confirmed_at` and
converge confidence as `c' = c + (1 − c) · α` with `α` configurable
(default 0.3). Contributions SHALL be retained and auditable through
the domain seam.

#### Scenario: Replay of identical evidence is idempotent
- **WHEN** the same observation (same contribution identity) is delivered twice
- **THEN** the second delivery changes no confidence, mention, or contribution entry

#### Scenario: Replay after revision is ignored
- **WHEN** identical evidence is replayed after its record was superseded
- **THEN** the disposition is `ignored_superseded` and nothing is refreshed

#### Scenario: Distinct evidence converges confidence
- **WHEN** the same subject/kind/content is observed from two different sessions
- **THEN** confidence rises toward but not to 1.0 per the formula, and both contributions are retained

### Requirement: Correction chain semantics

A correction SHALL create a new record whose `supersedes` names the old
record id, and SHALL flip the old record's `status` to `superseded`
with `superseded_by` pointing back. The new record SHALL inherit the
superseded record's `kind` unless an explicit kind is supplied — the
chain, not the kind, marks the correction. Chains SHALL be followable
in both directions, and reads and recall SHALL exclude `superseded`
records unless explicitly requested.

#### Scenario: Correcting a preference
- **WHEN** a correction supersedes an active record and the full history is listed
- **THEN** the old record shows `status=superseded` with `superseded_by` set, and the new record shows `supersedes` naming the old id and inherits its kind

#### Scenario: Superseded records hidden by default
- **WHEN** a superseded record exists and recall/list runs without an include flag
- **THEN** the superseded record is absent from results but retrievable via the history `ids` filter

### Requirement: Corrections are never resurrected

An observation whose normalized content exactly matches a superseded
record SHALL NOT create or reactivate any record: the disposition SHALL
be `ignored_superseded` and the revision chain remains authoritative.

#### Scenario: Stale replay of a corrected fact is ignored
- **WHEN** a preference was revised and a later observation replays the old content exactly
- **THEN** no new active record is created, the disposition is `ignored_superseded`, and the correction chain is unchanged

### Requirement: Distilled-only write paths

Alaya SHALL accept writes through exactly two paths: the agent/user
tool surface, and trusted host operations on the seam. Conversation
storage SHALL NOT write alaya directly: conversation content reaches
alaya only as distilled artifacts (observations, entities,
relationships) from the distillation job, carrying `source: distiller`
provenance naming the originating session and execution. Raw
transcripts SHALL NOT be persisted in alaya.

#### Scenario: Session end alone writes nothing
- **WHEN** a session ends and the distillation job has not run
- **THEN** alaya contains no record of that session's content

#### Scenario: Distilled records carry distiller provenance
- **WHEN** the distillation job persists an observation derived from session S, execution E
- **THEN** the record's provenance is `source: distiller` with S/E named, and its content is the distilled statement, not the raw transcript

### Requirement: Entity object

An entity SHALL carry: a server-assigned id (prefixed `ent_`), `type` — the coarse root, one of the seven, unchanged — and `ontology_type`, the key of the precise registry entry (empty reads as the root), `name`, a `normalized_name` (NFC, casefold, collapsed), normalized `aliases`, `confidence`, `mention_count`, `last_mentioned_at`. A precise type that is not accepted SHALL be refused on write with the accepted types listed.

#### Scenario: Alias normalization on write
- **WHEN** an entity is upserted with alias `"  PostGres "`
- **THEN** the stored alias is the normalized form `postgres` and matches later name references of any casing

#### Scenario: A precise type under a root
- **WHEN** an entity is upserted with the accepted type `database`, a descendant of `tool`
- **THEN** it reads back with `type: tool` and `ontology_type: database`, and a search for the root `tool` returns it

#### Scenario: An undeclared precise type is refused
- **WHEN** an entity is upserted with a precise type that is neither accepted nor an alias of one
- **THEN** the write is refused naming the type and listing the accepted ones

### Requirement: Relationship object
A relationship SHALL carry: an id (`rel_`), `from`/`to` entity ids, a `type` that is a registry relation key for every NEW write (a stored label is grandfathered on reads), `confidence` (a corroboration heuristic), the creating `provenance`, `created_at`, and the derived summary `support`, `basis`, `first_supported_at`, `last_supported_at`, `type_status`.

#### Scenario: Relationship endpoints are entity ids
- **WHEN** a relationship created via name references is read back
- **THEN** its `from` and `to` fields contain resolved entity ids, not the input names

#### Scenario: A legacy edge is honest
- **WHEN** an edge created before contributions is read
- **THEN** it keeps its fields, shows `unrecorded: 1` in its basis mix, and reports support from its creating provenance's session only

#### Scenario: A stored label the registry never took
- **WHEN** an edge carries a label that is not a valid key and so was never registered
- **THEN** its `type_status` is `unregistered`; nothing is rewritten

### Requirement: Name-or-id references

Entity and relationship references in write inputs MAY be given as ids or
as names/aliases; the host SHALL resolve names via normalized match or
create the entity when no match exists.

#### Scenario: Name reference resolves to existing entity
- **WHEN** a relationship write references `"Postgres"` and an entity exists with alias `postgres`
- **THEN** the relationship links to that entity's id without creating a duplicate

### Requirement: Observation batch and disposition

A `memory_remember` input SHALL be a bounded batch of observation
objects: `kind`, `content`, optional `subject` (default `user`), `tags`,
`confidence`, and optional `entities` (names or ids). The output SHALL
return one result per observation: the stored memory record plus a
`disposition` of `created` or `merged`. Validation SHALL be
all-or-nothing: one invalid observation rejects the batch with no
partial writes.

#### Scenario: Batch preserves order
- **WHEN** a multi-observation batch is remembered
- **THEN** results return one-per-observation in input order, each with its own disposition

### Requirement: Dossier object

A `knowledge_about` output SHALL contain: an optional resolved `entity` (with
aliases) or a `subject` summary, a `records` page of active memory records
referencing the target, and a `neighborhood` of entities and relationships
within the requested depth. Every component SHALL be empty-able rather
than null when nothing matches.

#### Scenario: Dossier composes its parts
- **WHEN** a target resolves to an entity with two referencing records and one neighbor
- **THEN** the dossier carries the entity, a two-item records page, and a one-relationship neighborhood

### Requirement: Recall request

A recall request SHALL accept: a textual `query`, optional filters
(`kinds`, `tags`, `subject`, `entity_ids`, `since`, `until`), a `limit`
(default 10, maximum 100 — beyond is `invalid_input`), and an optional
`include_superseded` flag.

#### Scenario: Limit bounds enforced
- **WHEN** a recall request sets `limit` to 101
- **THEN** the request fails with `invalid_input` naming the bound

### Requirement: Recall result

A recall result SHALL be a page of hits, each hit carrying the record,
a `score`, and the matched `lanes` (`keyword`, `vector`, `graph` — at
least one). Vector matching engages only when the host supplies a query
embedding and the record carries one; its absence SHALL NOT fail the
request.

```json
{ "items": [ { "record": { "...": "memory record object" }, "score": 0.83, "lanes": ["keyword", "graph"] } ], "next_cursor": "..." }
```

#### Scenario: Lane attribution present
- **WHEN** a hit matched full-text content and also references a filtered entity
- **THEN** the hit's `lanes` contains both `keyword` and `graph`

### Requirement: Page envelope and cursor

All list-shaped outputs (recall, listing, entity search, graph results)
SHALL use one envelope: `items` plus an optional opaque `next_cursor`.
An absent `next_cursor` means the end of the result set. Cursors SHALL be
stable across pagination for a fixed underlying dataset and SHALL NOT
leak internal state.

#### Scenario: Full pagination walk
- **WHEN** results exceed one page and the consumer follows `next_cursor` until absent
- **THEN** every matching item is returned exactly once, in the same order as an unbounded request

### Requirement: Error envelope and codes

Every failing operation SHALL return `{ "error": { "code": "...",
"message": "...", "detail": ... } }` with a closed code set:
`invalid_input`, `not_found`, `conflict`, `unavailable`. Unknown or
malformed write fields SHALL be `invalid_input`; missing referenced
records SHALL be `not_found`; duplicate creation constraints SHALL be
`conflict`; provider/database unavailability SHALL be `unavailable`.

#### Scenario: Missing record read
- **WHEN** a read names a record id that does not exist
- **THEN** the response is `not_found` with the id in the message, not an empty success

### Requirement: Wire serialization rules

All transfer objects SHALL serialize as JSON objects with snake_case field
names, RFC3339 UTC timestamps, closed string enums, and optional-absent
fields omitted (never null). Writes SHALL reject unknown fields; reads
SHALL tolerate them. Evolution SHALL be additive-only — new optional
fields, new enum values only via a contract revision — never renames,
removals, or type changes.

#### Scenario: Unknown write field rejected
- **WHEN** a write payload includes a field not in the contract
- **THEN** the operation fails with `invalid_input` naming the field

#### Scenario: Forward-compatible read
- **WHEN** a payload from a newer producer carries an unknown field and is only read
- **THEN** the unknown field is ignored and the known fields deserialize without error

### Requirement: Ontology type object

An ontology type SHALL carry: `id` ("kind:key"), `kind`, `key`, `name`, `definition`, `aliases`, `parent_id` (empty for a root), `status`, `origin`, `support` (distinct sessions whose valid proposals match name, parent and definition), `usage` (entities or relationships typed with it), `decided_by`, `decided_at`, and `revision`. A proposal SHALL carry the type id, the session, the proposed definition and parent, whether it was valid, its refusal reason, and host-stamped provenance.

#### Scenario: A pending type shows its support
- **WHEN** two distinct sessions have proposed `editor` under `tool` with the same definition
- **THEN** the type reads `proposed` with `support: 2` and both proposals are listed with their sessions

#### Scenario: Conflicting evidence does not count
- **WHEN** a third session proposes `editor` under `tool` with a different definition
- **THEN** support stays 2 and the conflicting proposal is listed for review

### Requirement: Relationship contribution
A contribution SHALL record one corroboration of an edge: a derived id (`distiller:` edge+session; `agent:` edge+host execution), the relationship id, the host-stamped provenance, the union of supporting record ids, the strongest basis, the requested type when it differs, the asserted endpoints, and `created_at`. Contributions SHALL be append-only; an agent call without an execution records a unit and does not converge the edge.

#### Scenario: An agent's repeated connect converges once per execution
- **WHEN** `knowledge_connect` repeats the same edge within one execution
- **THEN** one contribution exists, a repeat adds no convergence, and a later execution adds a second unit that converges once

#### Scenario: Same-batch citations fold into one unit
- **WHEN** one session's extraction asserts the same edge twice, once `stated` and once `implied`, citing different records
- **THEN** one contribution exists with the union of the record ids and the basis `stated`
