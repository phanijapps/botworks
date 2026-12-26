---
id: openspec.changes.archive.2026-12-18-accept-and-dispatch-connector-events.proposal
title: Accept and dispatch connector events — proposal
type: change
area: openspec
status: archived
summary: Registered connector workers can establish their identity and negotiate permissions.
tags: [openspec, connector, providers, session]
updated: 2026-12-19
---
# Proposal

## Why

Registered connector workers can establish their identity and negotiate permissions. They need a durable way to submit a synthetic event and start its configured lead agent.

## What Changes

- Slice 2 adds authenticated event submission and receipt lookup on the dedicated connector listener. It validates the event, resolves one operator-owned route, and commits the event and its dispatch obligation together.
- Slice 3 dispatches accepted work using Karta's existing keyed goal admission. It recovers after restart and processes events in acceptance order within a session.
- Keep integration wire types and credentials outside the durable work ledger.
- The milestone uses synthetic workers and local fixtures. Provider delivery, reply jobs, and automatic inbound resubmission belong to later slices.

## Capabilities

### New Capabilities

- `connector-event-ingress` covers connection-scoped event intake, routing, durable receipts, and lead-agent dispatch.

### Modified Capabilities

## Impact

The two HTTP operations enter the production OpenAPI contract before code generation and handlers. The daemon reuses connector registration authority, normal root-agent eligibility, research sessions, keyed goal receipts, and run lifecycle events. [Connector Spec v1](../../../../docs/architecture/design/connector-spec-v1.md)
