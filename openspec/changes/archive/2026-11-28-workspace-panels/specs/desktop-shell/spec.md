# desktop-shell

## MODIFIED Requirements

### Requirement: Independently collapsible workspace sidebars
The workspace SHALL provide left navigation, a central chat area, and a right context panel. Each sidebar SHALL have an accessible independent toggle. Unimplemented destinations and context tools SHALL display explicit TODO or coming-soon content rather than imply completed functionality.

#### Scenario: Toggle desktop sidebars
- **WHEN** a user collapses either sidebar and then expands it
- **THEN** the central chat uses the available space and the other sidebar's state and current conversation remain unchanged

#### Scenario: Open placeholder destination
- **WHEN** a user selects an unfinished Wards or configuration navigation destination
- **THEN** the shell displays a named placeholder with its future purpose and an explicit not-implemented label
- **AND** no tool, filesystem, or daemon operation occurs

#### Scenario: Open the live context panel
- **WHEN** a user opens the right context panel for a session
- **THEN** it shows the active session's live context (chat-modes) and closing it changes nothing about the session's stream

#### Scenario: Width states with rules
- **WHEN** the window is wide enough to dock both panels and the user collapses the left sidebar
- **THEN** it becomes an icon rail with named buttons and focus-accessible tooltips, the centre gains the difference, and the right panel's width stays at its own preference (it never grows because the left shrank)
- **AND** hiding the left sidebar removes its track while the header toggle remains
- **AND** below the docking widths the panels open as overlays with an accessible close control and backdrop dismissal, as before, and the desktop preferences are untouched

#### Scenario: The centre keeps its floor at every width
- **WHEN** the user drags the left sidebar to its maximum while the window is at the left docking width, or prefers both panels at their maximum while the window is at the two-panel docking width
- **THEN** each panel's effective width is capped so the centre keeps at least its floor, and a capped panel returns to its preferred width once the window or the other panel allows it

#### Scenario: Preferred width survives a small window
- **WHEN** the user resizes a panel and later shrinks the window below the docking width, then widens it again
- **THEN** the panel returns to the width the user chose; the viewport never overwrites the preference

## ADDED Requirements

### Requirement: Panels are resizable with keyboard parity
Each docked panel SHALL have a separator on its inner edge: pointer drag and keyboard (arrow keys, Home/End, a reset) resize it within bounds, the centre keeps a minimum width, and the separator exposes its role, orientation, controlled panel and current value.

#### Scenario: Resize by pointer and by keyboard
- **WHEN** the user drags the left separator or focuses it and presses the arrow keys
- **THEN** the left sidebar's width changes within its bounds, the centre never drops below its floor, and the separator's value reflects the width

#### Scenario: Reset to the default width
- **WHEN** the user double-clicks the separator or presses Enter on it
- **THEN** the panel returns to its default width

### Requirement: Panels toggle by shortcut and recover focus
The left sidebar SHALL toggle between expanded and rail, hide and show, and the right panel SHALL toggle docked and closed, by keyboard shortcuts that never fire for modifier-free keystrokes or while a modal is open. When a docked panel collapses or closes while focus is inside it, focus SHALL move to its header toggle.

#### Scenario: Shortcuts from the composer
- **WHEN** the user presses the left-sidebar shortcut while typing in the composer
- **THEN** the sidebar toggles and the composer's text and caret are unchanged

#### Scenario: Focus after a collapse
- **WHEN** focus is inside the right panel and the user closes it
- **THEN** focus moves to the header's right-sidebar toggle

### Requirement: Live indicators do not blink indefinitely
A running indicator SHALL be a static marker whose status is exposed to assistive technology; nothing the user needs SHALL run on a timer. Completion and failure remain announced through the existing live regions.

#### Scenario: A long run's indicator
- **WHEN** a run is in progress for longer than a few seconds
- **THEN** its indicator stays static and is announced as working, and the completion is announced when it lands
