---
id: openspec.changes.optimize-agent-execution-and-context.specs.tool-execution-efficiency.spec
title: Efficient tool execution requirements
type: change
area: openspec
status: active
summary: Bound wasted model and tool work while retaining authorization and execution order.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Bound wasted model and tool work while retaining authorization and execution order.

## ADDED Requirements

### Requirement: S07 Progress-aware retries

The system SHALL detect bounded patterns of unchanged evidence and repeated failures within one execution, offer corrective guidance and end persistent stalls explicitly within the existing hard limits. It SHALL never replay side effects automatically.

#### Scenario: Unproductive cycle

- **WHEN** a scripted model alternates two unchanged failures until the hard limit
- **THEN** the engine records its decision and ends or obtains a grounded answer in fewer rounds than the baseline.

#### Scenario: Valid repeated observation

- **WHEN** polling is explicitly bounded, evidence changes, or the user steers the task
- **THEN** the detector allows legitimate progress without treating matching arguments as proof of equivalence.

### Requirement: S08 Shell waits and cleanup

Shell execution SHALL preserve routing, isolation, hooks, cancellation and timeout semantics. The system SHALL distinguish setup from command wait and output processing, support bounded progress reporting and avoid silently rewriting commands.

#### Scenario: Intentional wait

- **WHEN** a requested long command remains active
- **THEN** progress reflects elapsed execution without fabricating completion or launching another process to poll it.

#### Scenario: Cancellation

- **WHEN** the user stops a shell with active children
- **THEN** the platform cleanup policy runs, captured output remains bounded and the terminal outcome records cancellation.

### Requirement: S09 Independent tool execution

Only operations with an explicit trusted guarantee of independence and read-only behavior MAY overlap. All other calls SHALL retain ordered execution. The scheduler SHALL bound concurrency, preserve per-call controls and associate every result with its original ID.

#### Scenario: Out of order completion

- **WHEN** independent reads complete in reverse order with one denial or failure
- **THEN** only authorized operations execute, their events remain attributable and the model receives one ordered outcome per call in the continuing round.

#### Scenario: Mixed batch

- **WHEN** an unknown tool, generic shell or write separates eligible reads
- **THEN** no call crosses the ordering barrier and cancellation stops pending dispatch and releases workers.
