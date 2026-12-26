---
id: openspec.changes.archive.2026-12-13-fix-quick-chat-work-status.specs.quick-chat-work-status.spec
title: Quick chat work status — spec
type: change
area: openspec
status: archived
summary: Quick Chat SHALL record a final assistant answer and completed execution together.
tags: [openspec, chat, session, frontend]
updated: 2026-12-14
---
## ADDED Requirements

### Requirement: Quick Chat completion reflects the saved answer

Quick Chat SHALL record a final assistant answer and completed execution together. Research engine reconciliation SHALL leave Quick Chat sessions alone.

#### Scenario: A Quick Chat exchange completes

- **WHEN** the final assistant reply is saved
- **THEN** the state API reports the execution as completed

#### Scenario: Repair an incorrectly interrupted exchange

- **WHEN** an existing Quick Chat execution was interrupted by the roster and its latest root message is a final assistant reply saved after that interruption
- **THEN** startup restores the completed status for that exchange
