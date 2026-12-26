---
id: openspec.changes.archive.2026-12-18-register-local-connector-worker.proposal
title: Register local connector worker — proposal
type: change
area: openspec
status: archived
summary: Karta needs to establish which external worker may act for a configured account before it lets workers submit events or claim replies.
tags: [openspec, connector, providers, contract]
updated: 2026-12-19
---
# Proposal

## Why

Karta needs to establish which external worker may act for a configured account before it lets workers submit events or claim replies. The approved [Connector Spec v1](../../../../docs/architecture/design/connector-spec-v1.md) defines that boundary and gives independent worker implementations a common protocol.

## What Changes

- Add an opt-in loopback listener dedicated to the connector worker API.
- Load explicit operator definitions, app and connection records, approved executable launch records, scoped worker credential verifiers, route declarations, and capability grants. Keep worker launch operator-managed for this milestone.
- Add authenticated `GET /api/connectors/v1/self` and `PUT /api/connectors/v1/manifest` for identity, declared limits, and versioned capability negotiation.
- Enable operators to disable a connection and revoke individual worker credentials. Verify the boundary with independent Python and Node workers using synthetic connections.
- Add provider events, goal dispatch, and reply jobs in later slices. Account linking, Settings, and managed installation follow the synthetic milestone.

## Capabilities

### New Capabilities

- `connector-worker-registration` covers the local listener, operator registration, connection-scoped worker credentials, and manifest negotiation.

### Modified Capabilities

## Impact

The production HTTP delta belongs in [the daemon OpenAPI contract](../../../../contracts/openapi.yaml), followed by regenerated clients and server bindings. Implementation will touch daemon boot and connector registration, local operator configuration, and conformance tests. The existing programmatic goal APIs keep their current authority and listener.
