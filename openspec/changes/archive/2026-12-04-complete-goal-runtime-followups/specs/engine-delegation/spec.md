## ADDED Requirements

### Requirement: Slow children receive goal-preserving steering
Elapsed time alone SHALL NOT terminate a child model call. Steering SHALL be delivered only at a safe boundary with the original goal and current constraints, and Karta SHALL distinguish queued, dispatched and confirmed states.

#### Scenario: Long-running child
- **WHEN** a child exceeds its observation threshold without a provider error
- **THEN** Karta reports waiting and queues a concise finish-efficiently instruction without cancelling, switching models or repeating work

#### Scenario: Explicit cancellation
- **WHEN** the user cancels the run
- **THEN** active children receive cancellation and completed research remains available
