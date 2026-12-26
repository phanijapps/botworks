## ADDED Requirements

### Requirement: The knowledge types surface

The daemon SHALL expose `GET /api/knowledge/types` (kind/status filters, a page), `GET /api/knowledge/types/{id}` (with its proposals), and `PATCH /api/knowledge/types/{id}` with `expected_revision` and one action — `accept` (a proposed type, or a retired/legacy name the operator has reviewed) or `retire`. A refusal SHALL be a typed 409 body and the decision SHALL require the daemon's API token when one is configured; every client SHALL use the generated clients.

#### Scenario: List and decide
- **WHEN** a client lists the accepted entity types and accepts a pending one with its current revision
- **THEN** the list shows the type as accepted with the decision recorded, and a second accept with the old revision is refused with `stale_revision` and the current revision

#### Scenario: The typed refusals
- **WHEN** a decision is refused (`stale_revision` + `current_revision`, `protected_root`, `live_children`, `accepted_limit`, `ancestor_not_accepted`, `name_collision`)
- **THEN** the 409 body carries that `code` and the daemon's reason

#### Scenario: A seed root cannot be retired
- **WHEN** a client sends `retire` for `entity:tool`
- **THEN** the daemon refuses with 409 `protected_root`

#### Scenario: The token guards the decision
- **WHEN** the daemon has an API token and the decision arrives without it
- **THEN** the daemon refuses with the token hint, as the shutdown endpoint does

#### Scenario: An exposed daemon without a token refuses the decision
- **WHEN** the daemon binds beyond the loopback with no API token and a decision arrives
- **THEN** it answers 403 with `token_required` (the contract's 403 Error body, exercised through the generated client), as the shutdown endpoint refuses

#### Scenario: A retired legacy name is accepted after review
- **WHEN** the operator accepts a retired legacy type with its current revision
- **THEN** it becomes accepted (decided by the operator, revision +1) and resolves for assignment again — unless an ancestor is not accepted (`ancestor_not_accepted`) or its key or an alias collides with an accepted type of the same kind (`name_collision`)
