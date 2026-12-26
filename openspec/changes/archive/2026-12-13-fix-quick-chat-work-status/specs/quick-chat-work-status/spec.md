## ADDED Requirements

### Requirement: Quick Chat completion reflects the saved answer

Quick Chat SHALL record a final assistant answer and completed execution together. Research engine reconciliation SHALL leave Quick Chat sessions alone.

#### Scenario: A Quick Chat exchange completes

- **WHEN** the final assistant reply is saved
- **THEN** the state API reports the execution as completed

#### Scenario: Repair an incorrectly interrupted exchange

- **WHEN** an existing Quick Chat execution was interrupted by the roster and its latest root message is a final assistant reply saved after that interruption
- **THEN** startup restores the completed status for that exchange
