## ADDED Requirements

### Requirement: The relationship detail endpoint
The daemon SHALL expose `GET /api/knowledge/relationships/{id}?limit=` (read-only, `Cache-Control: no-store` on every response, the GET policy of every other read): the relationship with its derived summary and its type's definition and status, plus its contributions — bounded, newest first, `truncated` — each with provenance, basis, requested type, asserted endpoints, record ids and hydrated records. An unknown id is 404.

#### Scenario: The evidence of an edge
- **WHEN** a client sends `GET /api/knowledge/relationships/{id}` for an edge with two contributions
- **THEN** the body lists both contributions with their provenance, bases, record ids and records, and the type's definition and status

#### Scenario: An unknown edge is 404
- **WHEN** the id does not exist
- **THEN** the daemon answers 404 `not_found`

#### Scenario: The dossier's edges carry their summary
- **WHEN** a client reads a dossier
- **THEN** every relationship carries `support`, `basis` (with `unrecorded` for a legacy edge), `first_supported_at`, `last_supported_at` and `type_status`
