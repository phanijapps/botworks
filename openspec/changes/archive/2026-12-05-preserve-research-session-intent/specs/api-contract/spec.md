## ADDED Requirements

### Requirement: Session state distinguishes original intent from latest analysis

The session-state contract SHALL expose the original research goal, original-analysis availability, and attributable analysis provenance separately from the existing latest per-run analysis and event identity. Existing fields SHALL retain their meanings and remain backward compatible.

#### Scenario: Original and latest differ
- **WHEN** the original research analysis succeeded and the latest run was bypassed
- **THEN** session state returns the original goal and analysis with provenance, as well as the latest bypass in the existing per-run field

#### Scenario: Unavailable or ambiguous legacy analysis
- **WHEN** the original goal is known but no original analysis can be reliably attributed
- **THEN** session state returns the goal and an explicit unavailable or ambiguous status without substituting a later analysis

#### Scenario: Quick chat and old clients
- **WHEN** a client reads a chat session or ignores the new optional fields
- **THEN** chat remains free of research intent and existing latest-analysis behavior remains consumable
