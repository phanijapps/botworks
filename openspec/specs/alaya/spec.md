# alaya Specification

## Purpose

Durable, cross-session memory and knowledge-graph storage for the daemon:
what is remembered, how it is recalled, how it is observable, and where it
persists — as a subsystem with its own local database, independent of the
session database.

## Requirements

### Requirement: Dedicated alaya database

The alaya capability SHALL persist BOTH domains — memory records and
the knowledge graph — in ONE dedicated local LadybugDB database rooted
at `<data-dir>/alaya/` (default `~/.zbot/data/alaya/`), including the
cross-domain links between them. Alaya data SHALL NOT be written
anywhere outside `<data-dir>/alaya/` — in particular not into the
conversations database (`zbot.db`), which alaya never reads or writes.
The database SHALL record its embedding dimension at creation and fail
subsequent opens with a typed `unavailable` error on dimension
mismatch, never silently re-index.

#### Scenario: Fresh start creates only the alaya database
- **WHEN** the daemon starts for the first time with alaya enabled
- **THEN** the alaya database is initialized under `<data-dir>/alaya/` and the session database file set is unchanged apart from normal session tables

#### Scenario: Memory survives daemon restarts
- **WHEN** a memory record is saved, the daemon restarts, and the same alaya database is reopened
- **THEN** the record is retrievable with its content and metadata intact

### Requirement: Durable memory records

The system SHALL support saving memory records that carry, at minimum: a
kind (e.g. fact, preference, correction), textual content, optional tags, a
confidence value, creation/modification timestamps, and provenance linking
the record to the session and execution it came from. Reading SHALL filter
by kind, tags, session, and time range, and SHALL paginate deterministically.

#### Scenario: Round-trip with provenance
- **WHEN** a memory record is saved with provenance referencing session S and execution E, then read back
- **THEN** the returned record matches the saved content and retains the S/E provenance and timestamps

#### Scenario: Deterministic filtered listing
- **WHEN** records of mixed kinds and tags are saved and a listing requests one kind ordered by creation time
- **THEN** the result contains only records of that kind in a stable, complete order across pages

### Requirement: Hybrid recall

The system SHALL answer recall queries with a single ranked result list
produced by the alaya-recall pipeline: the native full-text lane always
available, the native vector lane engaging when the host supplies a query
embedding and records carry embeddings, and the graph lane matching
entities referenced by the query. The result ordering SHALL be
deterministic for identical inputs, superseded records excluded unless
requested, and every hit SHALL attribute its matched lanes.

#### Scenario: Keyword-only recall works without embeddings
- **WHEN** records without embeddings are saved and a recall query with no query embedding is issued
- **THEN** results are ranked by the native BM25 lane (with or without the graph lane) and do not error

#### Scenario: Vector recall participates when embeddings exist
- **WHEN** records carry embeddings and the query supplies an embedding
- **THEN** the ranked list reflects vector similarity fused with keyword matches, and does not error when some records lack embeddings

### Requirement: Knowledge graph storage

The system SHALL store typed, named entities with aliases and confidence,
and typed, directed relationships between entities, each carrying provenance
(session/execution) and timestamps. Entity upserts SHALL be idempotent and
merge on normalized names or existing aliases rather than creating
duplicates.

#### Scenario: Upsert merges by normalized name
- **WHEN** the same entity name is upserted twice with different capitalization or an added alias
- **THEN** one entity remains, with the alias registered and mention metadata updated

#### Scenario: Relationships carry provenance
- **WHEN** a relationship is recorded as extracted from session S execution E
- **THEN** reading the relationship returns its type, direction, endpoints, confidence, and S/E provenance

### Requirement: Graph queries

The system SHALL support: neighbor lookup for an entity (with relationship
types and direction), bounded multi-hop traversal from a starting entity,
name and prefix search over entities and aliases, and extraction of a
subgraph around an entity up to a bounded depth. Empty or missing entities
SHALL return empty results, not errors.

#### Scenario: Bounded traversal
- **WHEN** a chain A→B→C exists and a 1-hop traversal from A is requested
- **THEN** B is returned and C is not

#### Scenario: Prefix search over aliases
- **WHEN** an entity has alias "Postgres" and a prefix search for "postg" is issued
- **THEN** the entity is found via its alias

### Requirement: Alaya work is observable

Every tool invocation SHALL publish one `AlayaToolInvoked` structured
event to the eventbus identifying the tool, outcome, error code on
failure, affected record or entity ids, host provenance, and a
timestamp. Trusted host operations that bypass the tool surface (future
distiller or embedding writes via the seam) SHALL publish events with
equivalent fields per their own change's spec — no alaya operation
SHALL silently skip publication. Publication is best-effort per the
eventbus contract; a failed publication SHALL NOT fail the operation.

#### Scenario: Saving a memory publishes an event
- **WHEN** a subscriber is attached to the eventbus and a memory record is saved through `memory_remember`
- **THEN** the subscriber receives a `AlayaToolInvoked` event naming the tool, the record, and its provenance

#### Scenario: Graph mutation publishes an event
- **WHEN** an entity is upserted through the knowledge graph
- **THEN** the subscriber receives a graph-mutation event identifying the entity and operation

### Requirement: Provider selection via configuration

The daemon SHALL select its alaya provider from user configuration,
defaulting to the built-in local provider (embedded database under
`<data-dir>/alaya/`). Configuration load or provider construction with
an unknown or uninitializable provider SHALL fail with a typed,
actionable error naming the provider — never a silent fallback. (Daemon
lifecycle wiring — constructing the provider at daemon startup — lands
with the first consumer change; until then the guarantee is enforced at
configuration load and provider construction.)

#### Scenario: Default is the local provider
- **WHEN** configuration is loaded with no alaya section and the provider is constructed
- **THEN** the local provider is active and the alaya database initializes under `<data-dir>/alaya/`

#### Scenario: Unknown provider fails loudly
- **WHEN** configuration names a provider that is not known to the daemon
- **THEN** provider construction fails with a typed error naming the configured provider and no alaya data is written

### Requirement: Embedding model is advanced configuration

The embedding model and dimension SHALL be configurable only via the
advanced configuration file (`alaya.embedding.model`,
`alaya.embedding.dim`), defaulting to `BAAI/bge-small-en-v1.5` at 384
dimensions. A replacement model with a different dimension MAY be
configured with an explicit dimension; the settings surface SHALL NOT
expose either knob as user-editable until reindex support exists, and a
database opened with a mismatched dimension fails with a typed error.
The database SHALL store embeddings at the configured fixed dimension
and maintain a native vector index over them.

#### Scenario: Replacement model with explicit dimensions is accepted
- **WHEN** configuration names another model with an explicit `dim`
- **THEN** the configuration loads, the dimension is recorded at database creation, and new records embed at that dimension

#### Scenario: Swap without explicit dimensions is rejected
- **WHEN** configuration names a non-default model without `dim`
- **THEN** configuration loading fails with an actionable error (reindex is not yet supported)

### Requirement: Local-first operation

All memory and knowledge-graph operations SHALL execute locally with no
network access, SHALL be safe for concurrent use from multiple goroutines
with transactional (all-or-nothing) semantics per logical operation, and
SHALL surface failures as typed errors rather than panics.

#### Scenario: Concurrent writes both persist
- **WHEN** two memory saves run concurrently
- **THEN** both records persist and each published event corresponds to exactly one saved record

#### Scenario: Closed or missing database yields a typed error
- **WHEN** an operation is attempted against a closed or missing memory database
- **THEN** a typed error is returned to the caller and no partial state is written

### Requirement: Legacy directory rename

When `<data-dir>/alaya/` is absent, the daemon SHALL rename the most recent legacy directory to it before opening — `khosha/` if present, else `chitta/` (one `rename` on the same filesystem) — and SHALL never re-create either. Any legacy directory that remains after resolution — whether `alaya/` existed or was just created — SHALL be left untouched and logged, with its database file's date, without advising removal.

#### Scenario: The recent legacy directory becomes the new one
- **WHEN** the daemon starts on a home with `<data-dir>/khosha/` and no `<data-dir>/alaya/`
- **THEN** the memory database is opened at `<data-dir>/alaya/` with every record and marker intact and `khosha/` no longer exists

#### Scenario: The older legacy directory is taken too
- **WHEN** the daemon starts on a home with `<data-dir>/chitta/`, no `<data-dir>/khosha/` and no `<data-dir>/alaya/`
- **THEN** `chitta/` is renamed to `alaya/` and opened there

#### Scenario: A fresh home creates only the new directory
- **WHEN** the daemon starts on a home with none of the three directories
- **THEN** `alaya/` is created and neither legacy directory is

#### Scenario: Both legacy directories, no new one
- **WHEN** the daemon starts on a home with `<data-dir>/khosha/` and `<data-dir>/chitta/` and no `<data-dir>/alaya/`
- **THEN** `khosha/` is renamed to `alaya/`, `chitta/` is untouched, and the log names it with its database's date

#### Scenario: The new one already exists
- **WHEN** the daemon starts on a home with `<data-dir>/alaya/` and a legacy directory
- **THEN** `alaya/` is used, the legacy directory is untouched, and the log names it with its database's date

### Requirement: Graph schema version 4 renames the meta table first

A graph database at schema version 2 or 3 SHALL migrate to version 4 at open by renaming its meta table — `ChittaMeta` at version 2, `KhoshaMeta` at version 3 — to `AlayaMeta` BEFORE any meta read (the embedding-dimension check and the distiller markers), so the recorded dimension and the markers are read from where they now live. A version 1 database SHALL run the version 2 migration after the rename.

#### Scenario: The meta table is carried forward
- **WHEN** a version 3 database (or a version 2 one) with `distilled:<session>` markers and a recorded dimension is opened
- **THEN** the version reads 4, `AlayaMeta` holds the same markers, the session is still skipped, and a different configured dimension is refused with the RECORDED one

#### Scenario: A version 1 database
- **WHEN** a version 1 database (its marker in `ChittaMeta`, its memory table at the old column type) is opened
- **THEN** the meta table is renamed first, the version 2 migration rebuilds the memory table, the markers survive and the version reads 4

### Requirement: Surviving legacy meta tables are folded in

Another legacy meta table that also survives the rename SHALL be folded into `AlayaMeta` (an existing key kept — the more recent table's values win) and dropped; when `AlayaMeta` already exists, the legacy rows are copied the same way and the old table dropped.

#### Scenario: No legacy table remains
- **WHEN** the migration has run on a database that had two legacy tables, or a legacy table next to `AlayaMeta`
- **THEN** neither `ChittaMeta` nor `KhoshaMeta` remains and the more recent table's values are the ones kept

### Requirement: The ontology is a registry in the database
The ontology SHALL live as data in the alaya database (schema version 6: version 5's registry tables plus the relationship contribution ledger): an `OntologyType` table with identity `id` ("kind:key") for entity AND relation types, seeded with the seven entity roots and the ten relation roots.

#### Scenario: A fresh database seeds the roots
- **WHEN** a database is created at schema version 5
- **THEN** the seven entity roots and the ten relation roots exist as accepted seed types, each with a definition and the prompt's aliases

#### Scenario: An entity type and a relation type may share a name
- **WHEN** an entity type `tool` and a relation type `tool` both exist
- **THEN** both are addressable — `entity:tool` and `relation:tool` — and neither shadows the other

#### Scenario: Existing names are registered, never rewritten
- **WHEN** a version 4 database with typed entities and relationships is opened
- **THEN** every distinct stored type string that is a valid key is registered verbatim as a retired legacy entry with its usage, no entity or relationship field changes, and a second open is a no-op

#### Scenario: The migration is proven on a copy first
- **WHEN** the version 4 → 5 step runs on a copy of a real database
- **THEN** record, entity, relationship and contribution counts and their sorted field digests are identical before and after, and every entity's precise type equals its root

#### Scenario: The v5 → v6 migration is proven on a copy first
- **WHEN** the step runs on a copy of a real database
- **THEN** every relationship's id, endpoints, type, confidence and provenance and every entity's precise type are identical before and after, no contribution is fabricated, the DDL re-run is a no-op, and the database reopens twice

### Requirement: Operator decisions on the registry

Only the daemon SHALL mutate the registry. An operator SHALL be able to accept a proposal (immediately, after validation) and retire a type (no new assignments; historical reads keep resolving; seed roots and types with live children are refused) — each against an expected revision, each recorded with who decided and when. The decision SHALL require the daemon's API token when one is configured.

#### Scenario: Retire blocks new assignments
- **WHEN** a type is retired and a write names it
- **THEN** the write is refused with the accepted types listed, and existing entities of that type still read back with it

#### Scenario: A stale revision is refused
- **WHEN** a decision arrives with a revision older than the type's current one
- **THEN** it is refused with the current revision in the body
