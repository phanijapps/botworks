## MODIFIED Requirements

### Requirement: The vault lives outside the daemon home

The ward vault root SHALL be a user-configured path (default OS-aware `~/Documents/wards`) outside `~/.zbot`: wards are user data and documented knowledge. A missing vault directory SHALL be created empty on first bootstrap. User files SHALL be preserved except when the user explicitly confirms deletion of their ward.

#### Scenario: First bootstrap creates the vault
- **WHEN** the daemon starts with no vault directory at the configured root
- **THEN** the directory is created and archetype templates are seeded; hand edits survive re-bootstrap

### Requirement: Wards are listable read-only

`GET /api/wards` SHALL list vault wards (name, archetype, lint status, canonical title when present); `GET /api/wards/{name}` SHALL return the parsed layout tree. Listing and detail SHALL not change ward files.

#### Scenario: List the vault
- **WHEN** the vault holds two wards, one linting clean and one with violations
- **THEN** both list with their archetype and lint status

#### Scenario: Read one ward's layout
- **WHEN** a ward with a conf is read
- **THEN** the response carries its parsed tree (node ids, kinds, matches)

## ADDED Requirements

### Requirement: Explicit ward deletion

The user SHALL be able to permanently delete one ward and its associated sessions after a confirmation that names the ward and explains the loss of its files and history. The daemon SHALL reject deletion of paths that are not actual ward directories and SHALL never follow links outside the selected ward.

#### Scenario: Confirm deletion
- **WHEN** the user confirms deletion of an idle ward
- **THEN** its directory and associated sessions disappear and unrelated wards and sessions remain

#### Scenario: Cancel deletion
- **WHEN** the user cancels the confirmation
- **THEN** the ward and its sessions remain unchanged

#### Scenario: Active work
- **WHEN** a run could be using a ward while its deletion is requested
- **THEN** deletion is refused without deleting files or sessions

#### Scenario: Failure or interruption
- **WHEN** deletion fails or the daemon stops during the operation
- **THEN** the operation is recoverable without silently losing undeleted sessions or files, and the user is not told deletion succeeded before its durable decision

#### Scenario: Path escape
- **WHEN** a deletion request names a hidden path, traversal, symbolic link, or a non-ward entry
- **THEN** it is refused without removing that entry or its target
