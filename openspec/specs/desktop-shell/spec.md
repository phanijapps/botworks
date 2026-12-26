# desktop-shell Specification

## Purpose

Provide a desktop-style z-Bot workspace with recognizable Open WebUI visual styling, accessible navigation, and room for future context tools.

## Requirements

### Requirement: Open WebUI desktop visual language

The shell SHALL closely match the inspected Open WebUI desktop visual language in light and dark themes: neutral surfaces, compact icon-and-label navigation, subtle separators, centered conversation, rounded composer, and a rounded settings dialog. It SHALL use Karta identity rather than Open WebUI branding.

#### Scenario: Desktop visual review
- **WHEN** the shell is reviewed at 1440 by 900 in both themes
- **THEN** its navigation density, surface hierarchy, typography, chat width, composer shape, and settings layout match the reference characteristics documented in the design
- **AND** the layout is a chat workspace rather than a dashboard of cards

### Requirement: Karta product identity

The visible app SHALL use Karta in the browser title, sidebar wordmark, assistant identity, composer accessible label, and settings identity. Its collapsed wordmark SHALL show K. Internal `zbot` identifiers, daemon contracts, and `~/.zbot/` paths SHALL remain unchanged by this visual rebrand.

#### Scenario: App identity across surfaces
- **WHEN** the user opens the app, collapses the left sidebar, views a reply, and opens Settings
- **THEN** the browser title and product labels identify Karta, with K shown in the collapsed rail
- **AND** no API or storage migration occurs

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

### Requirement: Responsive workspace

The shell SHALL keep the composer and main content usable from 375-pixel-wide screens through desktop sizes without page-level horizontal overflow. Below desktop sidebar breakpoints, sidebars SHALL become dismissible overlays rather than squeeze the conversation. Only one sidebar overlay SHALL be open at once.

#### Scenario: Narrow screen navigation
- **WHEN** the shell is used at 375 by 812 and a sidebar toggle is activated
- **THEN** an overlay opens with an accessible close control and backdrop dismissal
- **AND** closing it restores access and focus to the main workspace

#### Scenario: Return to desktop
- **WHEN** an open narrow-screen overlay crosses into desktop layout
- **THEN** stale backdrops, focus traps, and inert states are removed and the workspace remains operable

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

### Requirement: Daemon-independent local preview
The built shell SHALL run from local static assets with no daemon and no external network: navigation, themes, settings, and the chat's daemon-connection state remain usable. The SHELL writes no browser storage; remembering preferences is the daemon's job, under the user's home, when a daemon is present.

#### Scenario: Offline preview
- **WHEN** the built shell is served locally with no daemon and external network access blocked
- **THEN** navigation, themes, settings, and the chat's daemon-connection state remain usable using only local static assets
- **AND** reloading resets UI state to the defaults and no localStorage, sessionStorage, IndexedDB, or application cookies have been written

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

### Requirement: A theme applies everywhere without persistence
A theme SHALL be selected from Settings and applied to every surface. Every colour SHALL come from a three-tier token system — primitive ramps per theme, semantic roles written once per scheme, component tokens referencing roles only — and no surface SHALL carry a literal colour.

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

### Requirement: The rail peeks into a ward
While the left sidebar is an icon rail, resting the pointer on a ward icon for an intent delay, or pressing the right-arrow key on a focused ward icon, SHALL open a non-modal peek beside the rail that lists the ward's sessions — the warden and each session with its title, time hint and working indicator — exactly as the expanded sidebar lists them. The sidebar SHALL stay a rail and the remembered layout SHALL not change.

#### Scenario: Hover intent opens the peek
- **WHEN** the user rests the pointer on a ward icon in the rail for the intent delay
- **THEN** a non-modal peek opens beside the rail, named after the ward, listing its sessions
- **AND** the sidebar is still a rail and no layout preference was saved

#### Scenario: A passing pointer opens nothing
- **WHEN** the pointer moves down the rail across ward icons, each crossed in less than the intent delay
- **THEN** no peek opens and the icons' name tooltips behave as before

#### Scenario: The keyboard opens the peek
- **WHEN** a keyboard user focuses a ward icon and presses the right-arrow key
- **THEN** the peek opens (or stays open) and focus moves to its first session row — for a ward without sessions, to its start-the-warden action
- **AND** focusing a ward icon without the key shows only its name tooltip, so tabbing through the rail stays quiet

### Requirement: The peek is dismissible, hoverable and persistent
The peek SHALL meet WCAG 2.2 success criterion 1.4.13: dismissible with Escape without moving the pointer, open while the pointer is over it or focus is inside it, and closed once the pointer leaves both or focus leaves both, or when the layout changes under it. Opening, dismissing or closing it SHALL make no request and save nothing.

#### Scenario: The pointer crosses onto the peek
- **WHEN** the pointer moves from the ward icon onto the open peek
- **THEN** the peek stays open, and it closes shortly after the pointer leaves both

#### Scenario: Escape dismisses the peek
- **WHEN** the user presses Escape while the peek is open
- **THEN** the peek closes without the pointer moving: focus outside the peek stays where it is, and focus that was inside the peek returns to the ward icon
- **AND** the icon's name tooltip stays dismissed until the pointer leaves it, so no second surface takes the peek's place

#### Scenario: Focus leaving closes the peek
- **WHEN** focus moves from the peek to a control outside it and the ward icon, or the user presses the left-arrow key inside it
- **THEN** the peek closes, and after the left-arrow key focus is on the ward icon
- **AND** focus resting on the ward icon alone does not keep a hover-opened peek open once the pointer leaves; the right-arrow key reopens it

#### Scenario: A layout change closes the peek
- **WHEN** the sidebar expands, is hidden, the window crosses below the left docking width, or the peeked ward leaves the roster while the peek is open
- **THEN** the peek closes, and opening and closing it made no request and saved no layout preference

### Requirement: The peek acts without expanding
Activating a session row in the peek SHALL activate that session and close the peek, leaving the sidebar a rail. The peek SHALL offer the ward icon's own action — expand the sidebar and open the ward — and a ward with no sessions SHALL say so and offer to start its warden. Clicking, tapping or pressing Enter or Space on the ward icon SHALL keep that existing behaviour.

#### Scenario: Activate a session from the peek
- **WHEN** the user activates a session row inside the peek
- **THEN** that session becomes the active one, the peek closes, and the sidebar is still a rail

#### Scenario: Open in sidebar
- **WHEN** the user activates the peek's open-in-sidebar action
- **THEN** the sidebar expands and the ward opens as if the ward icon had been activated

#### Scenario: A ward with no sessions
- **WHEN** the peek opens for a ward that has no sessions
- **THEN** it says the ward has no sessions yet and offers to start its warden, which expands the sidebar and opens the ward

#### Scenario: The icon still expands and opens
- **WHEN** the user clicks, taps, or presses Enter or Space on a ward icon in the rail
- **THEN** the sidebar expands and the ward opens as before, and no peek is shown for a touch pointer

### Requirement: The Memory view is a main-navigation destination

The workspace navigation SHALL offer a Memory row beside Wards that opens the Memory view (the `memory` feature); the row SHALL carry an accessible name and tooltip like its neighbours and SHALL work with the sidebar collapsed to the rail.

#### Scenario: Opening the Memory view from the rail
- **WHEN** the sidebar is collapsed and the operator activates the Memory row
- **THEN** the main area shows the Memory view and the row is marked current

#### Scenario: Back to the conversation
- **WHEN** the operator picks a session in the rail
- **THEN** the conversation replaces the Memory view and the panel layout preference is untouched

### Requirement: Dialogs are engine-independent

The removal dialog ("Clear this conversation?" / "Delete this session?") SHALL
render as the same compact card in the Karta window's engine (WebKitGTK) and
in Chromium: the card sized to its content and centered, and the default
action carrying the app's focus ring whenever it is focused — a decision the
app makes, not one it leaves to the engines' `:focus-visible` heuristics.

#### Scenario: The removal card in WebKitGTK and Chromium

- **WHEN** the removal dialog is opened in either engine
- **THEN** the card is under 400 px tall and centered, and the "Cancel"
  button shows the app's focus ring

### Requirement: The font is declared, not inherited

The UI's sans font stack SHALL name the system face both engines resolve to
on Linux (`Noto Sans`) before the generic `sans-serif`, so the window's
engine and the browser tab use the same face by declaration rather than by
each engine's default; on platforms where an earlier entry exists (macOS,
Windows) it wins as before.

#### Scenario: The stack on Linux

- **WHEN** the UI's font stack is read on Linux
- **THEN** it names the system face (`Noto Sans`) before the generic
  `sans-serif`
