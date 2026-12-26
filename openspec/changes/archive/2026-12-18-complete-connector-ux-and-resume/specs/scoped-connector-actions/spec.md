---
id: openspec.changes.archive.2026-12-18-complete-connector-ux-and-resume.specs.scoped-connector-actions.spec
title: Scoped connector actions — spec
type: change
area: openspec
status: archived
summary: The first action profile SHALL permit only registered supported reads, including simulated provider reads and approved local managed read actions.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
## MODIFIED Requirements

### Requirement: Read interruption and effectful boundaries

The first action profile SHALL permit only registered supported reads, including simulated provider reads and approved local managed read actions. Once a read has begun, an expired attempt or lost result SHALL settle as result unavailable and SHALL NOT authorize an automatic re-execution. Unbegun leases MAY be reclaimed within the original deadline and advertised attempt limit. Existing effectful reply jobs SHALL retain their unknown-outcome and reconciliation rules.

#### Scenario: Worker exits after beginning a read

- **WHEN** a read attempt begins and the worker exits before reporting its outcome
- **THEN** Karta settles the invocation as result unavailable when the lease expires
- **AND** another worker cannot reclaim the begun read or trigger another provider call

## ADDED Requirements

### Requirement: Discover and invoke granted ready actions

During an eligible execution, Karta SHALL expose `karta connector list` with a bounded page of ready actions granted to both the calling and root agent. The list SHALL contain connection, scope, operation version and input schema, preserving complete schemas. Direct `karta connector call` and Bash-bridge invocation SHALL use the same execution authority, hooks and ledger.

#### Scenario: The assigned agent requests the Echo connector

- **WHEN** the agent discovers its ready actions and invokes the approved echo operation
- **THEN** the direct Karta command returns the exact typed result
- **AND** the Timeline records the action with the authenticated execution and without raw result data in the audit frame

#### Scenario: The caller has no matching grant

- **WHEN** an execution lists or invokes actions without the required grant or local-only policy permits no connector access
- **THEN** discovery omits unavailable actions and the unauthorized invocation creates no provider call
