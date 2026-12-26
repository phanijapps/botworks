# ward-vault Specification

## Purpose

Wards: self-describing directories of documented knowledge in a vault
outside ~/.zbot — vault config, typed layout schema, linter, archetype
templates, read-only listing.

## Requirements

### Requirement: The vault lives outside the daemon home

The ward vault root SHALL be a user-configured path (default OS-aware `~/Documents/wards`) outside `~/.zbot`: wards are user data and documented knowledge. A missing vault directory SHALL be created empty on first bootstrap. User files SHALL be preserved except when the user explicitly confirms deletion of their ward.

#### Scenario: First bootstrap creates the vault
- **WHEN** the daemon starts with no vault directory at the configured root
- **THEN** the directory is created and archetype templates are seeded; hand edits survive re-bootstrap

### Requirement: Wards carry a typed layout schema

Each ward MAY carry a `ward-conf.yaml` declaring its filesystem layout
as a declarative tree (node kinds file/directory, match patterns,
required/repeat flags, formats markdown/raw, $ref subtrees). The linter
SHALL validate a ward's actual tree against its conf and report typed
violations (missing required nodes, unexpected entries, format
mismatches). A ward without a conf is valid (generic freeform).

#### Scenario: Lint catches a missing required node
- **WHEN** a research-archetype ward is missing its canonical page
- **THEN** the lint report names the ward, the missing node id, and its expected match

#### Scenario: Freeform wards lint clean
- **WHEN** a ward has no ward-conf.yaml
- **THEN** it is listed with archetype generic and no lint violations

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

### Requirement: The ward orchestrates its own sessions

A ward SHALL be able to declare its orchestrator model in
`.zbot/config.yaml` (`provider`/`model`; either empty inherits the
daemon default). When a session bound to that ward runs, the ward's
model SHALL execute the hosted session — the intent analysis AND the
root run — in place of the picker default. The ward detail SHALL
expose the override for the UI.

#### Scenario: A bound ward overrides the picker default

- **WHEN** a session bound to a ward declaring `provider`/`model`
  runs a research send with a different picker default
- **THEN** the analysis and the root run execute on the ward's model
  and the transcript rows record that provider/model

#### Scenario: An unconfigured ward inherits

- **WHEN** the ward declares no override (or only one of the pair)
- **THEN** the picker default runs the session unchanged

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
