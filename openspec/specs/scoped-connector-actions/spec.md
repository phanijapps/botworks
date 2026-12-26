---
id: openspec.specs.scoped-connector-actions.spec
title: scoped-connector-actions Specification
type: spec
area: openspec
status: active
summary: Let an authorized Karta agent call a versioned connector operation on an approved account and receive a bounded typed result in the originating execution.
tags: [openspec, connector, wards, providers]
updated: 2026-12-19
---
# scoped-connector-actions Specification

## Purpose

Let an authorized Karta agent call a versioned connector operation on an approved account and receive a bounded typed result in the originating execution.

## Requirements

### Requirement: Registered action definitions and compatible negotiation

Karta SHALL require an operator-approved action name, immutable version, effect class, input schema, and result schema. A worker SHALL negotiate exact supported versions per connection. Worker declarations SHALL grant no authority. Action work SHALL be visible only to a worker with the negotiated version for its authenticated connection. Reply-only workers SHALL retain their established wire behavior.

#### Scenario: Reply-only worker polls with actions queued

- **WHEN** a reply-only worker polls and an action for the same account is queued
- **THEN** it receives only eligible reply work or an empty response

#### Scenario: Worker tries to change a schema

- **WHEN** a worker advertises new schema content or an unapproved version
- **THEN** Karta keeps the approved schema and offers no work for the unapproved version

### Requirement: Execution-bound action authorization

Karta SHALL derive the caller from the authenticated execution and resolve the exact action version, connection, and resource scope through operator policy. Effective access SHALL require the calling agent's grant, the execution's ward policy, current account authorization, and a compatible worker. Karta SHALL enforce these constraints at admission and again before `begin`. Delegated executions SHALL satisfy their own grants within the root execution's permitted scope.

#### Scenario: Granted lookup returns to the origin

- **WHEN** an authorized agent invokes the simulated record lookup on an approved account and collection
- **THEN** a compatible worker performs the read and the originating execution receives a result that conforms to the approved version

#### Scenario: Denied write produces zero provider calls

- **WHEN** an agent invokes the separately declared record creation action without a matching grant
- **THEN** Karta returns a stable denial and creates no claimable job or provider call

#### Scenario: Policy changes before execution

- **WHEN** an account or grant is revoked, the deadline passes, or the originating execution is cancelled before `begin`
- **THEN** the worker receives no provider-call authorization and queued or unbegun work is cancelled

### Requirement: Durable invocation and bounded result delivery

Karta SHALL admit one durable job per originating tool invocation. Replaying that identity with the same authorized request SHALL recover the same job and result within retention. Changing its input, version, or destination SHALL fail with an idempotency conflict. Workers SHALL receive a bounded deadline and a fenced lease. Karta SHALL validate result bytes and structure against the pinned schema and disclose results only to the still-authorized originating execution.

#### Scenario: Acknowledgment is lost

- **WHEN** a committed admission or valid result acknowledgment is lost
- **THEN** an identical replay returns the original outcome within retention without another provider call

#### Scenario: A result is malformed or too large

- **WHEN** a worker reports a successful action with a malformed or oversized result
- **THEN** Karta returns a typed failure to the caller without exposing the provider body or creating another job

#### Scenario: The result arrives after cutoff

- **WHEN** an authorized provider call returns after revocation, cancellation, or the invocation deadline
- **THEN** Karta withholds the result body from the originating execution
- **AND** any bounded drain records only the outcome for that exact previously begun attempt

### Requirement: Read interruption and effectful boundaries

The first action profile SHALL permit only registered supported reads, including simulated provider reads and approved local managed read actions. Once a read has begun, an expired attempt or lost result SHALL settle as result unavailable and SHALL NOT authorize an automatic re-execution. Unbegun leases MAY be reclaimed within the original deadline and advertised attempt limit. Existing effectful reply jobs SHALL retain their unknown-outcome and reconciliation rules.

#### Scenario: Worker exits after beginning a read

- **WHEN** a read attempt begins and the worker exits before reporting its outcome
- **THEN** Karta settles the invocation as result unavailable when the lease expires
- **AND** another worker cannot reclaim the begun read or trigger another provider call

### Requirement: Discover and invoke granted ready actions

During an eligible execution, Karta SHALL expose `karta connector list` with a bounded page of ready actions granted to both the calling and root agent. The list SHALL contain connection, scope, operation version and input schema, preserving complete schemas. Direct `karta connector call` and Bash-bridge invocation SHALL use the same execution authority, hooks and ledger.

#### Scenario: The assigned agent requests the Echo connector

- **WHEN** the agent discovers its ready actions and invokes the approved echo operation
- **THEN** the direct Karta command returns the exact typed result
- **AND** the Timeline records the action with the authenticated execution and without raw result data in the audit frame

#### Scenario: The caller has no matching grant

- **WHEN** an execution lists or invokes actions without the required grant or local-only policy permits no connector access
- **THEN** discovery omits unavailable actions and the unauthorized invocation creates no provider call
