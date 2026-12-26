---
id: openspec.changes.archive.2026-12-14-refine-agent-chat-layout-and-return.proposal
title: Refine agent chat layout and return — proposal
type: change
area: openspec
status: archived
summary: An empty agent chat starts with a technical identity row and a disabled Run details control above its welcome prompt.
tags: [openspec, prompts, chat, contract]
updated: 2026-12-19
---
# Proposal

## Why

An empty agent chat starts with a technical identity row and a disabled Run details control above its welcome prompt. The composer is ready, but the headline sits close to the top. Configure carries the user into the Agents directory and loses the route back to the chat that opened it.

## What Changes

- Remove the Run details control and its popover from dedicated agent chats. Keep existing work history and runtime warnings available.
- Add a quiet, agent-chat status bar below the composer for the agent handle, workspace context, and Configure.
- Center the agent welcome prompt in the usable transcript area before the first message.
- Make Back, Cancel, and successful Save in a chat-originated editor return to that exact conversation.

## Capabilities

### New Capabilities

- `agent-chat-workspace` covers dedicated agent chat layout, status metadata, and the Configure return path.

### Modified Capabilities

## Impact

The chat surface, shared workspace routing, and Agents editor. Existing APIs can provide the required metadata. Remove obsolete frontend code where it has no other surface, and retain backend contracts and persisted run records that support research and history.
