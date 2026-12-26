# ward-vault

## MODIFIED Requirements

### Requirement: Wards are listable read-only

`GET /api/wards` SHALL list vault wards (name, archetype, lint status,
canonical title when present); `GET /api/wards/{name}` SHALL return the
parsed layout tree — **both only when the daemon has a ward vault bound**.
A daemon with no vault bound SHALL NOT mount the ward routes at all (the
routing tree has no `/api/wards` pattern; a request is a plain 404), so a
product without wards does not advertise them. The contract documents this
as 404 on the ward operations (06, CONTRACT_CHANGE=1 — the former 503
"not wired" is removed).

#### Scenario: List the vault

- **WHEN** the vault holds two wards, one linting clean and one with violations
- **THEN** both list with their archetype and lint status

#### Scenario: Read one ward's layout

- **WHEN** a ward with a conf is read
- **THEN** the response carries its parsed tree (node ids, kinds, matches)

#### Scenario: No vault bound

- **WHEN** the daemon is built with no ward vault
- **THEN** `GET /api/wards` is 404 and the routing tree contains no
  `/api/wards` pattern
