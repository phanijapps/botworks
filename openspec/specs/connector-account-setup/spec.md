---
id: openspec.specs.connector-account-setup.spec
title: connector-account-setup Specification
type: spec
area: openspec
status: active
summary: Allow local operators to configure connector definitions and accounts, store secrets in the keyring, and link synthetic OAuth identities.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
# connector-account-setup Specification

## Purpose

Allow local operators to configure connector definitions and accounts, store secrets in the keyring, and link synthetic OAuth identities.

## Requirements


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
