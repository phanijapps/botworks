## MODIFIED Requirements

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

## ADDED Requirements

### Requirement: Ontology type object

An ontology type SHALL carry: `id` ("kind:key"), `kind`, `key`, `name`, `definition`, `aliases`, `parent_id` (empty for a root), `status`, `origin`, `support` (distinct sessions whose valid proposals match name, parent and definition), `usage` (entities or relationships typed with it), `decided_by`, `decided_at`, and `revision`. A proposal SHALL carry the type id, the session, the proposed definition and parent, whether it was valid, its refusal reason, and host-stamped provenance.

#### Scenario: A pending type shows its support
- **WHEN** two distinct sessions have proposed `editor` under `tool` with the same definition
- **THEN** the type reads `proposed` with `support: 2` and both proposals are listed with their sessions

#### Scenario: Conflicting evidence does not count
- **WHEN** a third session proposes `editor` under `tool` with a different definition
- **THEN** support stays 2 and the conflicting proposal is listed for review
