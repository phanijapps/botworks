## REMOVED Requirements

### Requirement: The memory browse endpoints

**Reason**: memory-browse-exposed — the loopback-only refusal (D-MB8) is replaced by the GET policy of every other read, by the operator's decision (the daemon and the frontend run on `0.0.0.0`). The requirement is re-added below with that one clause and scenario changed.

**Migration**: none for clients — the routes answer 200 where they answered 403 `loopback_only`; nothing else changes.

## ADDED Requirements

### Requirement: The memory browse endpoints follow the GET policy

The daemon SHALL expose four read-only endpoints over Alaya through a narrow injected reader: `GET /api/memory/records` (hybrid recall, top-N), `GET /api/memory/records/{id}/history`, `GET /api/knowledge/entities` and `GET /api/knowledge/entities/{id}`, with their wire schemas in the contract and `Cache-Control: no-store` on every response. They follow the GET policy of every other read: the Host guard on a loopback bind, served on an exposed bind (memory-browse-exposed).

#### Scenario: A query returns ranked records with lane attribution
- **WHEN** a client sends `GET /api/memory/records?q=package%20manager&limit=5`
- **THEN** the daemon answers up to 5 hits (`record`, `score`, `lanes`), ranked as the agent's `memory_recall` ranks the same args and limit, with no cursor

#### Scenario: Filters narrow the recall
- **WHEN** a client adds `kinds=preference&tags=user.tooling&entity_id=ent_pnpm`
- **THEN** only records matching every filter are returned

#### Scenario: The revision chain is walked both ways
- **WHEN** a client sends `GET /api/memory/records/{id}/history` for the middle record of a three-link chain
- **THEN** the page lists the whole chain oldest first; a chain longer than 20 is cut at 20 with `truncated: true`

#### Scenario: An unknown or reserved anchor is 404
- **WHEN** the id does not exist or belongs to a resource-index record
- **THEN** the daemon answers 404 `not_found`

#### Scenario: Entity search by prefix, by root, by precise type
- **WHEN** a client sends `GET /api/knowledge/entities?q=neo`, `…?type=other` or `…?ontology_type=tool`
- **THEN** entities with that prefix, that coarse root, or that precise type and its accepted descendants are returned; no parameters browses the first entities

#### Scenario: The dossier of an entity
- **WHEN** a client sends `GET /api/knowledge/entities/{id}?depth=1&limit=10`
- **THEN** the daemon answers the anchor, the active records referencing it (resource-index kinds excluded) and its neighbourhood, both capped by `limit`; a nil or non-matching anchor is 404

#### Scenario: The daemon's internal index never surfaces
- **WHEN** a resource-index record would appear in a recall, a history or a dossier
- **THEN** it is excluded from every one of them

#### Scenario: Malformed parameters are typed
- **WHEN** a client sends `limit=abc`, `kinds=nope`, `since=yesterday` or a blank `q`, through the generated bindings or the handler
- **THEN** the daemon answers 400 `invalid_input` in the `Error` envelope, naming the parameter

#### Scenario: Served on an exposed bind like every other read
- **WHEN** the daemon is bound beyond the loopback and one of the four routes is requested — even with malformed parameters
- **THEN** it answers as on loopback (a malformed request is the typed 400) with `Cache-Control: no-store`; a loopback bind still refuses a foreign Host with `host_forbidden`

#### Scenario: Nothing sensitive in the logs
- **WHEN** any of the four routes is served
- **THEN** the daemon logs status and count only — never the query, record content or driver errors
