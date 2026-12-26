# desktop-shell

## MODIFIED Requirements

### Requirement: Daemon-independent local preview
The built shell SHALL run from local static assets with no daemon and no external network: navigation, themes, settings, and the chat's daemon-connection state remain usable. The SHELL writes no browser storage; remembering preferences is the daemon's job, under the user's home, when a daemon is present.

#### Scenario: Offline preview
- **WHEN** the built shell is served locally with no daemon and external network access blocked
- **THEN** navigation, themes, settings, and the chat's daemon-connection state remain usable using only local static assets
- **AND** reloading resets UI state to the defaults and no localStorage, sessionStorage, IndexedDB, or application cookies have been written

### Requirement: Accessible overlays and theme control
Settings and narrow-screen sidebar overlays SHALL have names, managed focus, Escape dismissal, and focus restoration. Controls SHALL expose accessible names, selection or expanded state, and visible keyboard focus. Theme switching SHALL work in memory for a curated set of themes, each with a light and a dark variant, respect the system appearance unless overridden, and respect reduced-motion preferences.

#### Scenario: Keyboard settings flow
- **WHEN** a keyboard user opens Settings, moves through its controls, and presses Escape
- **THEN** focus remains within the dialog while open and returns to the opener on dismissal

#### Scenario: Theme preview
- **WHEN** the user switches themes
- **THEN** workspace, settings, placeholders, and interactive states use the selected theme immediately, with no browser write (the daemon remembers the choice under the user's home when present)

#### Scenario: System appearance
- **WHEN** the scheme is set to System and the operating system preference changes
- **THEN** the resolved light or dark variant follows it, and an explicit Light or Dark choice stays fixed

### Requirement: A theme applies everywhere without persistence
A theme SHALL be selected from Settings and applied to every surface. Every colour SHALL come from a three-tier token system — primitive ramps per theme, semantic roles written once per scheme, component tokens referencing roles only — and no surface SHALL carry a literal colour.

#### Scenario: Every surface follows the theme
- **WHEN** the user selects a theme
- **THEN** the workspace, the sidebars, the chat, the context panel and every dialog render with that theme's palette, and no element retains a colour from the previous theme

## ADDED Requirements

### Requirement: The daemon remembers the workspace layout and appearance
The daemon SHALL own the shell's preferred layout and appearance in one file under the user's home behind a typed GET/PUT contract, validate what it stores, write it atomically, and treat a missing or unparseable file as "no preferences". The shell SHALL apply stored preferences on start when the daemon answers, save the preferred state on user action (never a measured width), and keep working on defaults when the daemon does not answer.

#### Scenario: Reload restores the workspace
- **WHEN** the user changes a panel's mode or width, the tab, the theme or the scheme, and later reloads with the daemon running
- **THEN** the shell starts with those preferences and the derived layout follows from them

#### Scenario: Offline keeps the defaults
- **WHEN** the daemon does not answer
- **THEN** the shell starts and works on its defaults, preferences changed while offline are dropped silently, and no browser storage is written

#### Scenario: A broken file never blocks startup
- **WHEN** the preferences file is missing or cannot be parsed
- **THEN** the daemon reports no preferences, the shell uses its defaults, and the next save replaces the file atomically

#### Scenario: An action that races the load is kept
- **WHEN** the user toggles a panel before the stored preferences have arrived
- **THEN** the arriving preferences do not undo that toggle
