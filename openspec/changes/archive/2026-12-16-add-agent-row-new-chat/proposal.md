---
id: openspec.changes.archive.2026-12-16-add-agent-row-new-chat.proposal
title: Add agent row new chat — proposal
type: change
area: openspec
status: archived
summary: Starting a chat with an agent already visible in the Chats pane requires opening New chat and finding the same agent again.
tags: [openspec, chat, session, wails]
updated: 2026-12-19
---
# Proposal

## Why

Starting a chat with an agent already visible in the Chats pane requires opening New chat and finding the same agent again. A row action lets users start that chat directly.

## What Changes

- Reveal a trailing plus on an agent row when the row is hovered or has keyboard focus. Keep the action visible on touch layouts.
- Open a fresh session under that agent in one action. Clicking the agent name or avatar expands or collapses its history.
- Keep the New chat chooser available for users who want to browse agents or start a chat without one.

## Agent row polish

The hover highlight currently ends before the plus, and the chevron duplicates the row's history toggle. Give the row one rounded background with an inset plus, and remove the visible chevron. The plus starts a chat and the rest of the row opens history. Both controls keep independent focus.

## Capabilities

### New Capabilities

- `agent-chat-launch` covers direct chat creation from the agent roster.

### Modified Capabilities

None.

## Impact

The shared Chats sidebar on the web and in Wails, including the narrow navigation drawer. Both launch points use the existing session creation flow and API.
