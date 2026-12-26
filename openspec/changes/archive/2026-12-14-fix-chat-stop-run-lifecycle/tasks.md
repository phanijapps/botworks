---
id: openspec.changes.archive.2026-12-14-fix-chat-stop-run-lifecycle.tasks
title: Fix chat stop run lifecycle — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Make new agent and research chats idle shells.
tags: [openspec, chat, session, contract]
updated: 2026-12-19
---
# Tasks

## 1. Session and cancellation lifecycle

- [x] 1.1 Make new agent and research chats idle shells. Verify immediate create/list/state responses, the first submitted run, empty legacy shells, and failure cleanup.
- [x] 1.2 Define the additive cancellation identity in OpenAPI and regenerate clients. Publish it from the live owner, guard cancellation against stale identifiers, and cover external starts, startup or preflight failure, and the finish/cancel boundary.

## 2. Composer and regression coverage

- [x] 2.1 Separate submission, narration and Stop visibility. Reconcile cancellation state on terminal outcomes, disconnect, reconnect, session switch, and same-session continuation. Preserve Send, drafts, and steering.
- [x] 2.2 Add deterministic coverage for fresh agent and generic chats, true live runs, duplicate Stop, cancellation failure and lost responses, terminal status preceding transcript reconciliation, and stale responses crossing attempts or sessions. Run targeted backend and browser tests, product conformance, and native desktop verification.
