## ADDED Requirements

### Requirement: Host-validated model assignments for goal roles

Intent analysis SHALL propose model assignments for eligible goal roles from a host-supplied catalog. The host SHALL validate availability, role capabilities and configured local/cloud policy before use. Explicit user, ward and agent pins SHALL take precedence; rejected or absent assignments SHALL fall back with an observable reason.

#### Scenario: A research child is not pinned
- **WHEN** analysis proposes an available tool-capable model for an unpinned research agent
- **THEN** the child runs on that model and its handoff identifies the model and selection reason

#### Scenario: An agent has a configured model
- **WHEN** an agent has an explicit valid model pin and analysis proposes a different model
- **THEN** the pin wins and the selection source is visible

#### Scenario: An assignment is invalid
- **WHEN** analysis selects an unknown, unavailable, disallowed or incompatible model
- **THEN** the host rejects that assignment, records why, and applies the existing fallback without inventing a model

#### Scenario: A local-only policy applies
- **WHEN** a run or ward requires local execution
- **THEN** no analysis assignment may upgrade the role to a cloud model

#### Scenario: Cloud is permitted and preferred
- **WHEN** the configured cloud-first preference applies and eligible cloud models are available
- **THEN** the host applies that preference without overriding an explicit pin or local-only policy

#### Scenario: Analysis is bypassed
- **WHEN** analysis is unavailable or bypassed
- **THEN** existing explicit selection and fallback behavior remains in force
