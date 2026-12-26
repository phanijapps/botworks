---
id: openspec.changes.archive.2026-12-18-complete-connector-ux-and-resume.specs.connector-managed-resume.spec
title: Connector managed resume — spec
type: change
area: openspec
status: archived
summary: Preserve explicit local connector activation across Karta restarts while keeping each worker generation independently authorized and recoverable.
tags: [openspec, connector, wards, providers]
updated: 2026-12-19
---
## Purpose

Preserve explicit local connector activation across Karta restarts while keeping each worker generation independently authorized and recoverable.

## ADDED Requirements

### Requirement: Durable enable intent and exact approval

For supported Linux managed local read-action packages, Karta SHALL separate durable enable intent and startup policy from observed worker authority. Persistent approval SHALL bind package content, runtime identity, stable agent and ward identity, operation definitions and scope.

#### Scenario: An automatic connector survives Karta restart

- **WHEN** a locally approved automatic Echo connector is ready and Karta restarts
- **THEN** Karta revalidates its approval and starts exactly one new worker with a fresh generation and credential
- **AND** the matching current manifest is required before returning ready actions

#### Scenario: An installed legacy package lacks persistent approval

- **WHEN** the installation predates durable startup policy
- **THEN** it remains eligible for explicit activation and does not inherit automatic approval from its historical registration

### Requirement: Exclusive ownership and verified execution

Karta SHALL acquire exclusive daemon ownership for the canonical home before durable mutation. The managed supervisor SHALL use verified package copies and a per-connection process ownership lock. Automatic startup SHALL remain blocked on hosts without qualified recovery.

#### Scenario: Previous worker lifetime has not released ownership

- **WHEN** a replacement attempts to start while another guardian or worker holds that connection's lock
- **THEN** Karta prevents a competing launch and reports the recoverable blocker

### Requirement: Durable disable and scoped lifecycle reconciliation

Explicit disable or retirement SHALL transactionally fence automatic resume together with lifecycle cutoffs. App pause SHALL preserve individual desired states and resume SHALL only reevaluate previously enabled eligible automatic accounts.

#### Scenario: The user disables Echo

- **WHEN** Disable commits and the daemon restarts
- **THEN** Echo remains installed and disabled

#### Scenario: An app resumes a previously enabled managed connection

- **WHEN** an operator resumes a paused app
- **THEN** the supervisor reevaluates the previously enabled eligible automatic connection and leaves a disabled connection off

### Requirement: Bounded recovery of interrupted work

Karta SHALL fence prior generations and settle interrupted managed action invocations without transferring execute leases to a replacement worker. Automatic worker retries SHALL be bounded by persisted attempt accounting, delayed with jitter and restricted by current approval and lifecycle policy.

#### Scenario: The daemon is abruptly terminated

- **WHEN** Karta reopens an approved automatic connector after abrupt process loss
- **THEN** it establishes exclusive ownership and reconciles old work before creating new authority
- **AND** previous credentials and begun invocations cannot authorize another provider call

#### Scenario: The retry budget is exhausted

- **WHEN** the approved worker repeatedly fails to start
- **THEN** it enters attention required and does not retry indefinitely without explicit operator recovery

### Requirement: Restore and changed approval

Karta SHALL prevent automatic recovery after a detectable binding mismatch. The explicit connector recovery option SHALL clear saved startup approvals. Restoring every durable local record consistently requires the documented recovery procedure.

#### Scenario: A replacement agent has the same name

- **WHEN** the approved agent is deleted and recreated with a different registration identity
- **THEN** the replacement agent cannot inherit automatic execution approval

#### Scenario: A restored home requires fresh review

- **WHEN** an operator opens the restored home with connector recovery enabled
- **THEN** saved automatic approvals are revoked and fresh activation is required
