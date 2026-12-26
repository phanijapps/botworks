## ADDED Requirements

### Requirement: The Memory view is a main-navigation destination

The workspace navigation SHALL offer a Memory row beside Wards that opens the Memory view (the `memory` feature); the row SHALL carry an accessible name and tooltip like its neighbours and SHALL work with the sidebar collapsed to the rail.

#### Scenario: Opening the Memory view from the rail
- **WHEN** the sidebar is collapsed and the operator activates the Memory row
- **THEN** the main area shows the Memory view and the row is marked current

#### Scenario: Back to the conversation
- **WHEN** the operator picks a session in the rail
- **THEN** the conversation replaces the Memory view and the panel layout preference is untouched
