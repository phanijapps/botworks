## ADDED Requirements

### Requirement: Delegation outcomes require a usable result

Karta SHALL NOT report a successful task outcome for a blank visible response without a verified requested deliverable. It SHALL preserve a faithful lifecycle status and any observed finish reason. Configured evidence capabilities SHALL be checked before dispatch and require a matching successful operation for a successful task outcome.

#### Scenario: Reasoning fills the delegated output budget
- **WHEN** the model returns reasoning but no visible answer and Karta has verified no requested deliverable
- **THEN** the handoff is a non-success and preserves the observed reason when available

#### Scenario: A configured search requirement is unmet
- **WHEN** a delegate is required to search but has no allowed search capability
- **THEN** the handoff is blocked before model inference
- **AND** an unrelated successful tool call cannot satisfy that requirement when search is available but unused

### Requirement: Oversized read requests remain bounded and useful

Karta SHALL cap a positive delegation read length to the configured safe maximum rather than reject it solely for being too large. The same scoped reference authorization, offset validation, encoding and post-hook policy SHALL apply. The response SHALL report the actual next offset.

#### Scenario: The parent requests 14000 bytes from a saved response
- **WHEN** the reference is allowed and its offset is valid
- **THEN** the read returns no more than 4096 bytes and a continuation offset without revealing any denied response
