---
id: openspec.changes.archive.2026-12-18-manage-connector-removal.proposal
title: Manage connector removal — proposal
type: change
area: openspec
status: archived
summary: Trusted connector workers now have a complete synthetic reply round trip.
tags: [openspec, connector]
updated: 2026-12-19
---
## Why

Trusted connector workers now have a complete synthetic reply round trip. Operators need a way to stop new work, let authorized effects settle briefly, disconnect accounts, and remove or purge selected connector state.

## What Changes

- Add an operator-only preview and repeatable lifecycle operation.
- Persist a cutoff and fence inbound work, job claims, and begin authorizations.
- Allow result-only drain for an existing begun attempt and retain unresolved outcomes.
- Retire a selected external launch registration without deleting its executable or checkout. Purge connector records only with explicit approval and no unsettled work.

## Capabilities

### New Capabilities

- `connector-lifecycle` covers disable, disconnect, app removal, launch unregistration, cleanup, and purge.

## Impact

The daemon operator API, connector authority and ledger, CLI, and conformance fixtures change. Live OAuth, supervision of installed packages, and managed package files follow in later slices.
