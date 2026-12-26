---
id: openspec.changes.archive.2026-12-13-align-chat-agent-selector.proposal
title: Align chat agent selector — proposal
type: change
area: openspec
status: archived
summary: In the Chats sidebar, the agent selector measures 44 CSS pixels high in Linux Wails’ WebKitGTK engine and 36 CSS pixels high in Google Chrome with identical viewport, font settings, and agent options.
tags: [openspec, chat, svelte, wails]
updated: 2026-12-14
---
# Proposal

## Why

In the Chats sidebar, the agent selector measures 44 CSS pixels high in Linux Wails’ WebKitGTK engine and 36 CSS pixels high in Google Chrome with identical viewport, font settings, and agent options. The taller row also moves the chat list below it.

## What Changes

Give the closed selector and adjacent New chat button a shared height and vertical alignment. Keep the native options menu and the current agent-selection behavior. Use an underline for keyboard focus and neutral fills for selected sidebar rows.

## Capabilities

### New Capabilities

- `chat-agent-selector` governs the sizing and interaction of the agent selector beside New chat.

### Modified Capabilities

None.

## Impact

The Svelte Chats sidebar, shared design tokens, and cross-engine layout verification.
