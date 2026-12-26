# delegation-handoff Specification

## Purpose

A delegated run returns a bounded, structured handoff — status, outcome, the actual model, a summary, advisory next steps and artifact receipts — so the parent can tell an evidence-backed result from a mere completion, and a missing capability, unverified answer or unknown model stays visible rather than becoming evidence.

## Requirements

### Requirement: A delegate returns a structured handoff

Karta SHALL return bounded valid JSON with runtime execution status, a separate task outcome, observed model or null, a response summary and optional scoped full-response reference, advisory next steps, and artifact receipts. Karta SHALL persist the approved handoff for live and replay views. The handoff SHALL NOT grant permission or execute follow-ups.

#### Scenario: A large answer does not enter the parent context
- **WHEN** a child returns a write-up larger than the handoff budget
- **THEN** the parent receives valid bounded JSON with a scoped reference and may fetch allowed byte ranges of the full local response

#### Scenario: A delegate cannot write to the ward
- **WHEN** a child returns a write-up with no filesystem tools
- **THEN** Karta can store and reference its write-up without creating a ward artifact

#### Scenario: A handoff is replayed after restart
- **WHEN** a client reloads the Timeline after a delegation completes
- **THEN** the approved summary, observed model, outcome, follow-ups and artifact states match the live handoff without replaying the child

#### Scenario: A result hook blocks the response
- **WHEN** policy denies the child result
- **THEN** neither the parent nor the handoff Timeline detail receives the denied response or a newly readable reference

### Requirement: Required tool work has an honest outcome

Karta SHALL report blocked work without running a child when it can determine that a configured tool requirement cannot be met. If a child finishes without successful tool use despite an applicable tool-use requirement, the handoff SHALL report an unverified outcome, distinct from execution status.

#### Scenario: A configured tool requirement cannot be met
- **WHEN** a tool-required child has no usable tool outside of delegation and handoff plumbing
- **THEN** the parent receives a blocked outcome with a reason and the child model is not called

#### Scenario: Prose does not verify tool use
- **WHEN** a tool-required child replies with prose after its bounded nudge and records no successful qualifying tool use
- **THEN** the handoff is unverified and any permitted response remains locally readable

#### Scenario: Writing does not require a tool call
- **WHEN** a child with no tool-use requirement drafts from supplied material
- **THEN** its outcome is not marked unverified solely because it made no tool call
