## MODIFIED Requirements

### Requirement: Knowledge tools

The alaya capability SHALL expose exactly four knowledge-domain tools: `knowledge_connect` (unchanged in this slice), `knowledge_find_entities` (prefix/type search; a root or precise-type filter includes descendants), `knowledge_about` (dossier bridge), and `knowledge_schema` (read-only: the ontology's types with definitions, parents, status, support and usage).

#### Scenario: Tool inventory is complete and closed
- **WHEN** a client enumerates the alaya tools
- **THEN** exactly the eight tools above are listed across the two namespaces, each with its schema

#### Scenario: The schema tool explains a type
- **WHEN** `knowledge_schema` is called for kind `entity` and status `accepted`
- **THEN** each type returns its id, key, name, definition, aliases, parent, support sessions and usage count

### Requirement: Entity search tool semantics

`knowledge_find_entities` SHALL return a page of entities matching a prefix (over names and aliases) and an optional type filter — a root (`type`) or a precise type (`ontology_type`), each matching the type or any of its descendants — ordered by match rank then name then id; each result carries the root and the precise type.

#### Scenario: Alias prefix matches
- **WHEN** an entity has alias `Postgres` and `knowledge_find_entities` queries prefix `postg`
- **THEN** the entity is returned

#### Scenario: A root filter finds the subtypes
- **WHEN** `knowledge_find_entities` filters by the root `tool` and an entity's precise type is `editor`
- **THEN** the entity is returned with `type: tool`, `ontology_type: editor`
