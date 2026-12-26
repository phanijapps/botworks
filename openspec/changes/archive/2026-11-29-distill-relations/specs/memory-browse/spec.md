## ADDED Requirements

### Requirement: The relationship inspector
The Graph pane SHALL let the operator select an edge (chips on neighbour rows, `aria-pressed`) and show an inspector: the verb with its definition and registry status (with an app-callback link to the registry card), the basis mix, the distinct support count, first/last support, and the contributions with their provenance, records as cards and session links when resolvable. A legacy edge reads "evidence not recorded".

#### Scenario: Inspecting an edge
- **WHEN** the operator selects a relationship chip on a neighbour row
- **THEN** the inspector shows the verb's definition and status, "support: 2 sessions", the basis mix and both contributions with their records; the chip is pressed and the drawing highlights the edge

#### Scenario: A legacy edge
- **WHEN** an edge without contributions is selected
- **THEN** the inspector shows its provenance and "evidence not recorded" — never a support count above 1

#### Scenario: Keyboard only, rapid re-selection
- **WHEN** the operator presses → on a neighbour row, Enter on a chip, then quickly selects another chip
- **THEN** focus moves to the chips, the inspector opens, and the second selection's detail replaces the first — the first's late answer never renders
