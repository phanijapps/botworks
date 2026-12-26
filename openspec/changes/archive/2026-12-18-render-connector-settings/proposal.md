---
id: openspec.changes.archive.2026-12-18-render-connector-settings.proposal
title: Render connector settings — proposal
type: change
area: openspec
status: archived
summary: Registered connectors can be managed through the operator API and CLI.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
## Why

Registered connectors can be managed through the operator API and CLI. Settings should make their setup, authorization, routing and removal accessible through the same authority and persistence rules.

## What Changes

- Add a redacted operator inventory of registered apps and accounts, worker negotiation status, routing, action policy and the last recorded account lifecycle operation.
- Render app and account fields from their registered descriptors, with separate write-only secret controls.
- Show account authorization and provider event-source readiness separately. Resume an unexpired synthetic OAuth callback after reopening Settings.
- Require a fresh server preview and explicit confirmation before applying a connection lifecycle action.

## Capabilities

### New Capabilities

- `connector-settings` covers connector operator discovery, descriptor-driven forms, and account lifecycle confirmation in Settings.

## Impact

Adds an operator-only read endpoint and optional OAuth flow status. Uses existing guarded mutation routes and remains within the local product. Provider rollout, registration editing, and managed package installation are separate slices.
