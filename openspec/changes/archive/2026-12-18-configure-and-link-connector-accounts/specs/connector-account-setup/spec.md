---
id: openspec.changes.archive.2026-12-18-configure-and-link-connector-accounts.specs.connector-account-setup.spec
title: Connector account setup — spec
type: change
area: openspec
status: archived
summary: Karta SHALL expose declared fields and steps, validate scoped configuration, and keep secret values in the platform keyring.
tags: [openspec, providers, frontend]
updated: 2026-12-19
---
## ADDED Requirements

### Requirement: Shared operator setup metadata

Karta SHALL expose declared fields and steps, validate scoped configuration, and keep secret values in the platform keyring. Operator responses SHALL report only secret presence.

#### Scenario: Worker requests app setup

- **WHEN** a worker credential calls an operator setup operation
- **THEN** the request is refused and no setup data is disclosed

### Requirement: Verified account linking

Karta SHALL bind OAuth state to the target account, exact redirect, settings revision, and generation. It SHALL verify the provider account identity before enabling any scoped capability.

#### Scenario: Consent is partial

- **WHEN** the provider returns a verified account with only part of the requested consent
- **THEN** dependent worker grants reflect only the scopes actually authorized
- **AND** event-source readiness remains an independent status

#### Scenario: OAuth completion is stale or belongs to the wrong account

- **WHEN** a completion is expired, replayed, revoked, or returns a different account
- **THEN** Karta does not create or replace the link
