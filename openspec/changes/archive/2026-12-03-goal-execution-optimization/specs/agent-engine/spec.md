## ADDED Requirements

### Requirement: Observable goal plans

The system SHALL expose one attributed goal plan with task dependencies, acceptance criteria and step lifecycle. Plan updates SHALL be replayable and SHALL distinguish pending, running, completed, failed and cancelled work without presenting a second conflicting plan vocabulary.

#### Scenario: A plan step has a dependency
- **WHEN** a goal plan includes a step that depends on another unfinished step
- **THEN** the dependent step remains pending until its prerequisite reaches an allowed terminal outcome

#### Scenario: A client reconnects
- **WHEN** a client reconnects to a running or finished goal
- **THEN** it can reconstruct the current plan and attributed step outcomes from persisted state and events

### Requirement: Live execution phase telemetry

The daemon SHALL expose elapsed time, phase, model, completed-call usage and budget consumption per root and child while work runs, with queued and unavailable values explicit. Live and replayed state SHALL preserve attribution and SHALL NOT double-count overlapping wall time.

#### Scenario: A child is waiting for a provider
- **WHEN** a child is in a model call
- **THEN** clients can see its model, elapsed call time and completed usage without waiting for the child to finish

#### Scenario: Usage is unavailable
- **WHEN** the provider has not reported usage
- **THEN** telemetry indicates unknown or pending rather than zero consumption

### Requirement: Goal and retrieval budgets

Goal and child execution SHALL honor explicitly user-requested limits, while elapsed time alone SHALL NOT end model or agent execution by default. Research retrieval attempts MAY be bounded separately and SHALL NOT silently shorten unrelated shell or computation tasks. An explicitly exhausted budget SHALL retain completed work and show missing evidence.

#### Scenario: A source is unavailable
- **WHEN** a research source repeatedly times out
- **THEN** attempts stop at the retrieval budget and the result names the source as unavailable

#### Scenario: A run runs out of time
- **WHEN** a goal reaches a limit explicitly requested by the user with partial evidence
- **THEN** it stops further work and exposes the retained evidence and unfinished requirements without representing a complete answer

### Requirement: Goal-directed completion

The engine SHALL track the goal's acceptance requirements and permit a bounded stop when sufficient approved work is available. It SHALL distinguish verified, incomplete, conflicting, and unavailable evidence; no model's unsupported assertion alone SHALL establish satisfaction.

#### Scenario: Evidence supports a result
- **WHEN** required evidence and quality checks are satisfied
- **THEN** the system can synthesize and stop without continuing unrelated exploration

#### Scenario: Evidence remains incomplete
- **WHEN** time or source limits prevent satisfying a requirement
- **THEN** the user sees a partial outcome and its unresolved evidence gap

### Requirement: Context-efficient evidence reuse

The system SHALL measure context contribution and reuse authorized session-local evidence with provenance and freshness, while preserving explicit deny rules and the full durable audit record. Context reduction SHALL preserve required constraints, citations, and uncertainty.

#### Scenario: A sibling already fetched a source
- **WHEN** a child requests a still-valid approved source already obtained in the session
- **THEN** it can reuse the source and provenance without repeating the fetch, subject to access checks

#### Scenario: Evidence is denied or stale
- **WHEN** source content is blocked, inaccessible, or stale under its policy
- **THEN** it is not silently reused as approved current evidence

### Requirement: Provisional goal progress

The system SHALL make attributed partial findings available during a run, clearly distinguishing provisional evidence from final verified outcomes. A provisional result SHALL NOT be presented as the completed answer.

#### Scenario: One independent claim finishes
- **WHEN** one child supplies a partial evidence-backed result while other work continues
- **THEN** clients can display its provisional status and provenance before the whole goal completes
