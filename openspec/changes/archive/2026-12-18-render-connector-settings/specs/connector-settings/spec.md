---
id: openspec.changes.archive.2026-12-18-render-connector-settings.specs.connector-settings.spec
title: Connector settings — spec
type: change
area: openspec
status: archived
summary: Let a local operator configure and manage registered connector accounts in Settings with the same authority and lifecycle controls used by the CLI.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
## Purpose

Let a local operator configure and manage registered connector accounts in Settings with the same authority and lifecycle controls used by the CLI.

## ADDED Requirements

### Requirement: Operator inventory

Settings SHALL show registered apps and accounts with separate worker, authorization and event-source states. Settings SHALL show configured routes and action grants without implying provider connectivity or scope discovery. The operator inventory SHALL require the existing loopback and bearer-token authorization and SHALL omit secret values, verifiers and keyring references.

#### Scenario: A worker has announced a manifest

- **WHEN** the authenticated operator opens a registered account with a compatible manifest
- **THEN** Settings reports the worker announcement and shows distinct account authorization and event-source states

### Requirement: Descriptor-driven setup and authorization

Settings SHALL derive named form fields from the app or connection descriptor and save ordinary edits with the current revision. Secrets SHALL be entered through write-only controls and cleared from the form when submitted. For synthetic OAuth Settings SHALL allow starting authorization, completing an active callback, refreshing, and revoking through the operator API.

#### Scenario: Settings is reopened before a callback is completed

- **WHEN** the operator opens the same connection while its authorization attempt is unexpired and eligible
- **THEN** Settings exposes callback completion without revealing the state or verifier

### Requirement: Preview before changing account lifecycle

Settings SHALL display the server's affected scope, work counts, blockers, and cleanup expectations before applying a connection lifecycle operation. The confirmation SHALL use the preview's exact input and revision. Settings SHALL display the last applied operation from the daemon after reopening.

#### Scenario: A sibling shares the connector app

- **WHEN** the operator confirms disconnecting one connection
- **THEN** Settings applies only that previewed connection and the sibling remains enabled
- **AND** a stale preview requires a new preview and explicit confirmation
