---
id: openspec.changes.archive.2026-12-18-complete-connector-ux-and-resume.proposal
title: Complete connector ux and resume — proposal
type: change
area: openspec
status: archived
summary: The delivered connector workspace now covers package configuration, usage guides, account and agent association, safe package version maintenance, and automatic recovery of approved read-action wor…
tags: [openspec, connector, providers, contract]
updated: 2026-12-19
---
## Why

The delivered connector workspace now covers package configuration, usage guides, account and agent association, safe package version maintenance, and automatic recovery of approved read-action workers. The earlier specifications describe the first implementation increments and need a follow-up record for the behavior now shipped.

## What Changes

- Add declarative audited UX metadata, descriptor constraints, configuration readiness, account registration and revision-bound grant and route editing.
- Provide compact single-connection rows, consistent shared tabs, usage documentation and contextual mobile approval.
- Support reviewed compatible package replacement, rollback and inactive-copy removal.
- Discover and invoke ready connector actions through the assigned agent's direct Karta command path and Bash bridge.
- Preserve explicit enabled intent for trusted local managed read-action packages on Linux, using fresh generation credentials, process ownership, lifecycle fences and bounded retry recovery.

## Capabilities

### New Capabilities

- `connector-managed-resume` describes durable activation approval, startup, shutdown and recovery.

### Modified Capabilities

- `git-connector-import`: package review, activation approval, documented usage and version maintenance.
- `connector-settings`: connector workspace, ready-state projection, configuration, association and mobile approval.
- `scoped-connector-actions`: direct invocation and paged capability discovery, including trusted local reads.

## Impact

Changes are local to the existing connector registration, ledger, worker runtime, contract client, and desktop/mobile workspace. Live Telegram, general provider-backed launch, write actions, standalone workspace extensions, broker transports and generalized inbound retry remain separately scoped.
