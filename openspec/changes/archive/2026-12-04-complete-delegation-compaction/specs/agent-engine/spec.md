## ADDED Requirements

### Requirement: Exact goal evidence survives context reduction
Context reduction SHALL preserve the exact original and subsequent user instructions and authorized source evidence needed by the goal, including citations and qualifications regardless of citation format. It SHALL NOT expose denied sources or rerun tools to reconstruct evidence.

#### Scenario: Evidence and constraints fit
- **WHEN** the prepared request fits the model context
- **THEN** the model receives the authorized evidence and instructions intact, including the complete delegated material required by the goal

#### Scenario: Exact material cannot fit
- **WHEN** exact instructions and source evidence cannot fit within the selected model's input context
- **THEN** Karta stops before model dispatch and explains that a larger context or narrower task is needed

#### Scenario: Incomplete protected tool exchange
- **WHEN** a protected tool batch is incomplete or its authorization proof cannot be established
- **THEN** Karta retains the saved work and reports the gap without deleting, summarizing away, or rerunning the exchange
