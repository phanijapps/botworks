## ADDED Requirements

### Requirement: Ward deletion removes its sessions

Deleting a ward SHALL delete its current ward-bound research sessions and its unbound persistent warden, including their transcripts and execution history. Other unbound sessions and sessions bound to other wards SHALL remain. If the active session is removed, the client SHALL return to Quick Chat.

#### Scenario: Delete a ward with sessions
- **WHEN** deletion of an idle ward with a warden and research sessions succeeds
- **THEN** those sessions and their execution histories are removed and other sessions remain

#### Scenario: Open session is removed
- **WHEN** the currently displayed session belongs to a deleted ward
- **THEN** the client shows Quick Chat and removes the stale session URL
