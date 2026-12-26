# desktop-shell

## MODIFIED Requirements

### Requirement: The daemon remembers the workspace layout and appearance
The shell SHALL apply the daemon's stored preferences on start when the daemon answers, save the preferred state on user action (never a measured width), and keep working on defaults when the daemon does not answer or reports no preferences. The daemon's side of this contract — the file, the write order, validation, failure modes, and the absence of any agent surface — is specified in `api-contract`.

#### Scenario: Reload restores the workspace
- **WHEN** the user changes a panel's mode or width, the tab, the theme or the scheme, and later reloads with the daemon running
- **THEN** the shell starts with those preferences and the derived layout follows from them

#### Scenario: Offline keeps the defaults
- **WHEN** the daemon does not answer
- **THEN** the shell starts and works on its defaults, preferences changed while offline are dropped silently, and no browser storage is written

#### Scenario: A broken file never blocks startup
- **WHEN** the daemon reports no preferences because the file is missing or cannot be parsed
- **THEN** the shell uses its defaults, and the next save replaces the file through the daemon

#### Scenario: An action that races the load is kept
- **WHEN** the user toggles a panel before the stored preferences have arrived
- **THEN** the arriving preferences do not undo that toggle
