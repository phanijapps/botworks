## ADDED Requirements

### Requirement: Legacy chitta directory rename

When `<data-dir>/khosha/` is absent and `<data-dir>/chitta/` exists, the daemon SHALL rename the old directory to the new one before opening (one `rename` on the same filesystem) and SHALL never re-create `chitta/`. When both exist, the daemon SHALL use `khosha/`, leave `chitta/` untouched, and log that both exist without advising removal.

#### Scenario: The old directory becomes the new one
- **WHEN** the daemon starts on a home with `<data-dir>/chitta/` and no `<data-dir>/khosha/`
- **THEN** the memory database is opened at `<data-dir>/khosha/` with every record and marker intact and `chitta/` no longer exists

#### Scenario: A fresh home creates only the new directory
- **WHEN** the daemon starts on a home with neither directory
- **THEN** `khosha/` is created and `chitta/` is not

#### Scenario: Both directories exist
- **WHEN** the daemon starts on a home with both `<data-dir>/chitta/` and `<data-dir>/khosha/`
- **THEN** `khosha/` is used, `chitta/` is untouched, and the log names both without advising removal

### Requirement: Graph schema version 3 renames the meta table first

A graph database at schema version 2 SHALL migrate to version 3 at open by renaming `ChittaMeta` to `KhoshaMeta` BEFORE any meta read — the embedding-dimension check and the distiller markers — so the recorded dimension and the markers are read from where they now live. Only when both tables exist SHALL rows be copied (an existing key kept) and the old table dropped. A version 1 database SHALL run the version 2 migration after the rename.

#### Scenario: The meta table is carried forward
- **WHEN** a version 2 database with `distilled:<session>` markers and a recorded dimension is opened
- **THEN** the version reads 3, `KhoshaMeta` holds the same markers, the session is still skipped, and a different configured dimension is refused with the RECORDED one

#### Scenario: The old table is gone
- **WHEN** the migration has run
- **THEN** no `ChittaMeta` table remains
