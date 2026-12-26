---
id: openspec.changes.archive.2026-12-18-deliver-and-recover-connector-replies.proposal
title: Deliver and recover connector replies — proposal
type: change
area: openspec
status: archived
summary: Accepted events now run the configured Karta lead.
tags: [openspec, connector, providers, contract]
updated: 2026-12-19
---
## Why

Accepted events now run the configured Karta lead. Slices 4 and 5 complete the synthetic round trip through a durable same-origin reply job and evidence-based recovery.

## What Changes

- Adopt the five approved job operations on the dedicated worker listener.
- Create one reply job from the durable root answer and the event's stored origin.
- Use fenced execution and reconciliation leases, retained acknowledgements, and an operator-approved synthetic evidence verifier.
- Test worker and daemon interruption against a local fake provider, counting provider effects.

## Capabilities

### New Capabilities

- `connector-reply-delivery` covers durable replies, worker job operations, and uncertainty recovery.

## Impact

The worker OpenAPI profile, connector ledger, keyed result handoff, synthetic fixtures, and operator guide change. Connection drain and removal are Slice 6.
