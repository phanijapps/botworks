---
id: openspec.changes.archive.2026-12-18-manage-connector-removal.specs.connector-lifecycle.spec
title: Connector lifecycle — spec
type: change
area: openspec
status: archived
summary: Karta SHALL require operator authorization and a fresh preview before mutating connector lifecycle state.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
## ADDED Requirements

### Requirement: Scope and confirm connector changes

Karta SHALL require operator authorization and a fresh preview before mutating connector lifecycle state. Apply SHALL be repeatable by operation ID and reject conflicting reuse.

#### Scenario: Registration changes after preview

- **WHEN** an operator submits an approved preview after a new account or route changes its scope
- **THEN** the stale request has no effect and requires a fresh preview

### Requirement: A cutoff fences new effects

A committed disable or removal SHALL prevent new admissions and begin authorizations for the affected generation. Only captured begun attempts and their original credential can report during the bounded drain. Hard revocation SHALL end credential access immediately.

#### Scenario: One account is disconnected during delivery

- **WHEN** the operator disconnects one account while a reply attempt is begun
- **THEN** the sibling account continues working
- **AND** the original worker can report that begun attempt within the drain
- **AND** unsettled attempts become unknown at cutoff expiry without replay

### Requirement: Remove only selected local and provider state

Karta SHALL retain history by default, keep external files outside removal, and expose provider cleanup independently of local success. Purge SHALL reject unsettled work and preserve retired identity fencing.

#### Scenario: Cleanup is unavailable

- **WHEN** local removal commits and the provider cannot perform approved cleanup
- **THEN** local access stays blocked after restart and the cleanup status remains visible
