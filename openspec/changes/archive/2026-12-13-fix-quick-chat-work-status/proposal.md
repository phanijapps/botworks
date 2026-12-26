---
id: openspec.changes.archive.2026-12-13-fix-quick-chat-work-status.proposal
title: Fix quick chat work status — proposal
type: change
area: openspec
status: archived
summary: Quick Chat saves its final answer while leaving the execution open.
tags: [openspec, chat, session, frontend]
updated: 2026-12-14
---
## Why

Quick Chat saves its final answer while leaving the execution open. Research run cleanup can then mark the completed exchange interrupted.

## What Changes

- Save the final answer and completion status together.
- Scope the live engine reconciliation to research sessions.
- Repair saved Quick Chat results when a final answer arrived after the session roster interrupted the exchange.

## Capabilities

### New Capabilities

- `quick-chat-work-status` covers accurate Quick Chat completion and repair.

### Modified Capabilities

## Impact

Daemon chat and boot, and the execution store. The existing state API continues to report the stored execution status.
