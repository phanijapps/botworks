---
id: openspec.specs.connector-settings.spec
title: connector-settings Specification
type: spec
area: openspec
status: active
summary: Let a local operator configure and manage registered connector accounts in Settings with the same authority and lifecycle controls used by the CLI.
tags: [openspec, connector, providers, session]
updated: 2026-12-19
---
# connector-settings Specification

## Purpose

Let a local operator configure and manage registered connector accounts in Settings with the same authority and lifecycle controls used by the CLI.

## Requirements

### Requirement: Operator inventory

The Connectors workspace SHALL show registered apps and accounts with separate worker, authorization and event-source states. The workspace SHALL show configured routes and action grants without implying provider connectivity or scope discovery. The operator inventory SHALL require the existing loopback operator authorization, including the scoped desktop session and SHALL omit secret values, verifiers and keyring references.

#### Scenario: A worker has announced a manifest

- **WHEN** the authenticated operator opens a registered account with a compatible manifest
- **THEN** Connectors reports the worker announcement and shows distinct account authorization and event-source states

### Requirement: Descriptor-driven setup and authorization

Connectors SHALL derive named form fields from the app or connection descriptor and save ordinary edits with the current revision. Secrets SHALL be entered through write-only controls and cleared from the form when submitted. For supported synthetic OAuth Connectors SHALL allow starting authorization, completing an active callback, refreshing, and revoking through the operator API.

#### Scenario: Settings is reopened before a callback is completed

- **WHEN** the operator opens the same connection while its authorization attempt is unexpired and eligible
- **THEN** Connectors exposes callback completion without revealing the state or verifier

### Requirement: Preview before changing account lifecycle

Connectors SHALL display the server's affected scope, work counts, blockers, and cleanup expectations before applying a connection, app or launch lifecycle operation. The confirmation SHALL use the preview's exact input and revision. Connectors SHALL display the last applied operation from the daemon after reopening.

#### Scenario: A sibling shares the connector app

- **WHEN** the operator confirms disconnecting one connection
- **THEN** Connectors applies only that previewed connection and the sibling remains enabled
- **AND** a stale preview requires a new preview and explicit confirmation

### Requirement: Compact installed connector navigation

Connectors SHALL present a single-connection connector as one row with its icon, name and effective status. App management SHALL remain reachable through its detail tabs. Multi-account connectors SHALL offer access to individual accounts and shared app settings.

#### Scenario: Echo is enabled

- **WHEN** Echo is the single connection of its app and the worker is ready
- **THEN** the installed list displays one Echo row with an enabled status and green indicator
- **AND** Manage, App settings and Usage guide remain accessible

### Requirement: Typed setup and scoped association

Karta SHALL validate descriptor constraints server-side, provide field-associated errors, and retain write-only secret handling. Operators SHALL be able to register a disabled account under an available launch and review revision-bound route and action grant changes for stopped drained accounts.

#### Scenario: A proposed assignment overlaps an existing route

- **WHEN** an operator previews overlapping enabled inbound routes
- **THEN** Karta rejects the assignment rather than allowing ambiguous routing

### Requirement: Contextual mobile activation approval

Ordinary remote clients SHALL receive redacted app status. The desktop SHALL display mobile activation approval controls when a request is pending or approved, without a permanent header button. Approved mobile starts SHALL be temporary and SHALL NOT widen durable local execution approval.

#### Scenario: A mobile approval request arrives

- **WHEN** the operator opens Connectors with a pending mobile request
- **THEN** the matching code and explicit approval or decline controls appear
- **AND** after approval the operator can revoke the access

### Requirement: Independent startup preference and runtime status

Connectors SHALL show durable desired state separately from observed worker readiness. Supported automatic-start approval SHALL appear in activation and install confirmations. Operators SHALL be able to change an approved startup policy or retry the exact current approved binding with its revision.

#### Scenario: An enabled connector is recovering

- **WHEN** its worker has exited temporarily while the durable intent is enabled
- **THEN** the workspace shows recovery status and permits a durable Disable
