## MODIFIED Requirements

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

## ADDED Requirements

### Requirement: Relationship contribution
A contribution SHALL record one corroboration of an edge: a derived id (`distiller:` edge+session; `agent:` edge+host execution), the relationship id, the host-stamped provenance, the union of supporting record ids, the strongest basis, the requested type when it differs, the asserted endpoints, and `created_at`. Contributions SHALL be append-only; an agent call without an execution records a unit and does not converge the edge.

#### Scenario: An agent's repeated connect converges once per execution
- **WHEN** `knowledge_connect` repeats the same edge within one execution
- **THEN** one contribution exists, a repeat adds no convergence, and a later execution adds a second unit that converges once

#### Scenario: Same-batch citations fold into one unit
- **WHEN** one session's extraction asserts the same edge twice, once `stated` and once `implied`, citing different records
- **THEN** one contribution exists with the union of the record ids and the basis `stated`
