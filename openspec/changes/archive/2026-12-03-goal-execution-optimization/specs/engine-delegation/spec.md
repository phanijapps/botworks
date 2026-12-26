## ADDED Requirements

### Requirement: Independent delegations can run concurrently

The engine SHALL execute independent sibling delegations concurrently within a bounded configured limit, preserving each call's identity, tool result pairing, execution attribution, and durable lifecycle. Dependent or conflicting work SHALL remain ordered or be rejected with an explicit reason.

#### Scenario: Three independent research calls
- **WHEN** a parent emits three independent child calls and the concurrency limit permits three
- **THEN** all three start before any completes, each result maps to its original call, and the parent receives all outcomes in call order

#### Scenario: Limit reached
- **WHEN** the concurrency limit is reached
- **THEN** additional children remain visibly queued and start only when a slot becomes available

### Requirement: Concurrent child isolation and cancellation

Concurrent children SHALL retain independent attribution and authorization, respect parent cancellation, and coordinate shared state and conflicting ward writes. The engine SHALL NOT claim isolation that it cannot enforce for arbitrary shell side effects.

#### Scenario: Parent cancels
- **WHEN** the user cancels a parent with running and queued children
- **THEN** queued children do not start, running children receive cancellation, and each child records its actual terminal outcome

#### Scenario: Children target the same ward file
- **WHEN** concurrent child work has conflicting write targets
- **THEN** writes are safely serialized or refused rather than silently overwriting one another

### Requirement: Feed-backed child handoffs

The Timeline SHALL receive bounded handoffs and authorized shared-feed references. The parent SHALL receive the complete approved write-up and relevant, reauthorized evidence when they fit; otherwise it SHALL stop with an actionable explanation. Hooks and source permissions SHALL remain enforced. Private child transcripts SHALL NOT be copied.

#### Scenario: A child shares a finding
- **WHEN** a child completes with an approved finding promoted to the session feed
- **THEN** the parent can read the authorized finding through its reference without receiving the child's private transcript

#### Scenario: A child response contains details beyond its summary
- **WHEN** the approved child write-up contains evidence or constraints not present in its bounded summary
- **THEN** the parent receives that exact authorized material without relying on the model to request a reference, while Timeline events retain only their compact approved receipt

#### Scenario: Complete evidence cannot fit or be reauthorized
- **WHEN** the full relevant material would exceed the parent model's context or its source permissions cannot be rechecked
- **THEN** Karta stops before the next parent model call and explains the limit or authorization gap without silently reducing the material or replaying work


### Requirement: Slow model and child work is steered toward completion

Elapsed time alone SHALL NOT cancel or fail an in-flight model call or child. Karta SHALL report waiting and queue goal-preserving steering for the next safe delivery boundary. Explicit user cancellation and explicitly requested run limits remain effective.

#### Scenario: Slow non-streaming provider
- **WHEN** a model call remains pending beyond the observation threshold without a provider error
- **THEN** the request remains in flight, the user sees waiting and queued steering without a claim it was delivered, and no timeout failure, duplicate request, or silent provider switch is produced

#### Scenario: Safe steering boundary
- **WHEN** a slow child reaches a boundary that accepts steering
- **THEN** the child receives the original goal, applicable constraints, remaining criteria and a concise instruction to finish efficiently, without replaying prior work

#### Scenario: User cancellation or real provider failure
- **WHEN** the user cancels or the provider reports a real failure
- **THEN** Karta records the actual cancellation or failure and retains completed work
