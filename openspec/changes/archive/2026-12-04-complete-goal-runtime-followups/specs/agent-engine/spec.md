## ADDED Requirements

### Requirement: Slow model work remains cancellable without implicit timeout
Elapsed time alone SHALL NOT fail a model request. Karta SHALL report waiting and queue goal-preserving steering for a safe boundary; explicit cancellation, user-requested limits and genuine provider errors SHALL retain their meaning.

#### Scenario: Slow request
- **WHEN** a streaming or non-streaming request exceeds the observation threshold without an error
- **THEN** it remains in flight, waiting is visible, and queued steering is not represented as delivered or sent through a duplicate request

#### Scenario: Consumer disconnects
- **WHEN** a streaming consumer closes while the provider is silent
- **THEN** the provider stream is cancelled and resources are released without waiting for another chunk

### Requirement: Evidence review binds the actual goal and authorized sources
An independent review SHALL use reauthorized source evidence and the complete current intent, including accepted steering. Legacy evidence without adequate provenance SHALL be excluded; a verdict SHALL remain labeled unverified.

#### Scenario: Steering or source changes during review
- **WHEN** accepted steering or a source permission changes before the verdict commits
- **THEN** Karta revalidates the complete intent and sources or declines the verdict without duplicating inference
