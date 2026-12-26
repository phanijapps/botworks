---
id: openspec.changes.archive.2026-12-14-fix-chat-stop-run-lifecycle.proposal
title: Fix chat stop run lifecycle — proposal
type: change
area: openspec
status: archived
summary: A new agent chat briefly offers Stop run before anyone submits a message.
tags: [openspec, chat, session, contract]
updated: 2026-12-19
---
# Proposal

## Why

A new agent chat briefly offers **Stop run** before anyone submits a message. Creating the saved conversation also inserts a running execution. The immediate session-list refresh can read it as live before the reconciliation grace period expires. On the reported session, the daemon later recorded that empty execution as interrupted while the session remained created with zero messages.

The composer also treats a pending send request as a live run. That can expose Stop before the engine accepts cancellation or keep it visible after the run ends while the client refreshes the transcript.

## What Changes

- Create new agent and research chats as idle session shells.
- Show Stop only while the selected session has a current run that accepts cancellation. Keep send, steer, and transcript synchronization on their existing paths.
- Make cancellation safe across repeated clicks, terminal transitions, session switches, and successive runs in the same session.

## Capabilities

### New Capabilities

- `chat-stop-run-lifecycle` covers when the composer offers and removes Stop, and which run the action can affect.

### Modified Capabilities

## Impact

Research session creation and admission, the daemon's session state and cancellation contract, and the shared composer. The behavior applies to agent chats and cancellable agent runs launched through Quick Chat.
