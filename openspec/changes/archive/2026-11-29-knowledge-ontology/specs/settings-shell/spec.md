## ADDED Requirements

### Requirement: The Knowledge types card

Settings → Advanced SHALL include a "Knowledge types" card over the contract surface: the registry by kind and status with definitions, support and usage; accept and retire with a confirmation; a refused decision (a stale revision, a protected root, live children, the accepted cap) SHALL be shown with its reason, never swallowed.

#### Scenario: A pending type is accepted
- **WHEN** the user accepts a pending type in the card and confirms
- **THEN** the type shows as accepted with its decision and the card's counts update

#### Scenario: A refused retire explains itself
- **WHEN** the user tries to retire a seed root
- **THEN** the card shows the daemon's reason and the type stays accepted
