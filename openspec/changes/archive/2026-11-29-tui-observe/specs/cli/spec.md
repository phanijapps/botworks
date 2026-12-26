# cli

## ADDED Requirements

### Requirement: The TUI observes and steers
`zbot tui` SHALL be an interactive terminal program over the same contract as the other clients: a session list, the selected session's live thread, and a composer. It SHALL be operable with the keyboard alone and SHALL quit cleanly.

#### Scenario: List and select
- **WHEN** `zbot tui` starts against a daemon
- **THEN** it lists the sessions grouped as the web sidebar groups them, and selecting one opens its thread

#### Scenario: The thread replays, then goes live
- **WHEN** a session with history is selected
- **THEN** its recorded events render first, the replay boundary is marked once, and live events render as they arrive — a frame that arrives twice around the boundary renders once

#### Scenario: The composer streams the answer
- **WHEN** the user types a message and presses Enter in the composer
- **THEN** the message is sent through the streaming endpoint, the assistant's answer streams into the thread, and a typed failure renders inline

#### Scenario: Keyboard only
- **WHEN** the program is used without a mouse
- **THEN** every action is reachable by key, the focused pane is visible, and `q` quits cleanly

#### Scenario: The contract-only rule holds
- **WHEN** a change makes the TUI import a package of the backend module other than the generated client (its subtree)
- **THEN** `task gates:backend` fails under rule 5.5b
