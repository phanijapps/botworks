## MODIFIED Requirements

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
