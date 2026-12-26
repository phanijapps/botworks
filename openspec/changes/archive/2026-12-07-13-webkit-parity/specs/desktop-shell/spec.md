# desktop-shell

## ADDED Requirements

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
