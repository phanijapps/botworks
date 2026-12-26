## ADDED Requirements

### Requirement: Ward research sessions can be deleted
The shell SHALL offer explicit confirmed deletion for ordinary ward-bound research sessions. Successful deletion SHALL remove the session's transcript, Timeline, compactions, and execution tree atomically without altering the ward, its files, or other sessions. Quick Chat and persistent wardens SHALL retain their existing clear behavior.

#### Scenario: Confirm deletion of the active ward session
- **WHEN** the user confirms deletion of an idle ordinary ward research session
- **THEN** it disappears from navigation with no leftover execution history, and the shell falls back without affecting the ward or its other sessions

#### Scenario: An active session is not deleted
- **WHEN** the target has an admitted live run
- **THEN** deletion is refused and both the session and its history remain available
