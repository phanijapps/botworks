# desktop-shell

## MODIFIED Requirements

### Requirement: Accessible overlays and theme control
Settings and narrow-screen sidebar overlays SHALL have names, managed focus, Escape dismissal, and focus restoration. Controls SHALL expose accessible names, selection or expanded state, and visible keyboard focus. Theme switching SHALL work in memory for a curated set of themes, each with a light and a dark variant, respect the system appearance unless overridden, and respect reduced-motion preferences.

#### Scenario: Keyboard settings flow
- **WHEN** a keyboard user opens Settings, moves through its controls, and presses Escape
- **THEN** focus remains within the dialog while open and returns to the opener on dismissal

#### Scenario: Theme preview
- **WHEN** the user switches themes
- **THEN** workspace, settings, placeholders, and interactive states use the selected theme without a network request or persistent write

#### Scenario: System appearance
- **WHEN** the scheme is set to System and the operating system preference changes
- **THEN** the resolved light or dark variant follows it, and an explicit Light or Dark choice stays fixed

## ADDED Requirements

### Requirement: A theme applies everywhere without persistence
A theme SHALL be selected from Settings and applied to every surface without a network request or persistent write until a daemon-owned preference exists. Every colour SHALL come from a three-tier token system — primitive ramps per theme, semantic roles written once per scheme, component tokens referencing roles only — and no surface SHALL carry a literal colour.

#### Scenario: Every surface follows the theme
- **WHEN** the user selects a theme
- **THEN** the workspace, the sidebars, the chat, the context panel and every dialog render with that theme's palette, and no element retains a colour from the previous theme

### Requirement: Every theme is measured
Each theme SHALL meet WCAG 2.2 AA contrast for its text, muted text, primary fill and focus indicator against its own surfaces in both variants, and a High Contrast theme SHALL reach 7:1 for text.

#### Scenario: Contrast holds in every theme
- **WHEN** the token set is generated
- **THEN** every semantic colour pair in every theme and variant meets its contrast threshold, verified by a test that names the pair and its measured ratio on failure

### Requirement: The theme picker is operable by keyboard
Settings SHALL offer an Appearance section with a theme picker that is a radio group operable with arrow keys, Home and End, exposes the checked theme, applies a selection immediately as a preview, and offers a reset to the default theme and system scheme.

#### Scenario: Pick a theme by keyboard
- **WHEN** a keyboard user moves through the theme cards and selects one
- **THEN** the selected card reports checked, the whole shell changes at once, and the scheme control offers System, Light and Dark with the current one checked
