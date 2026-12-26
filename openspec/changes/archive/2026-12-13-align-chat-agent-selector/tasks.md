---
id: openspec.changes.archive.2026-12-13-align-chat-agent-selector.tasks
title: Align chat agent selector — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Apply shared control sizing to the closed agent selector and New chat button, with a theme-aware chevron and visible keyboard focus.
tags: [openspec, chat, desktop, wails]
updated: 2026-12-14
---
# Tasks

## 1. Chats action row

- [x] 1.1 Apply shared control sizing to the closed agent selector and New chat button, with a theme-aware chevron and visible keyboard focus.
- [x] 1.2 Preserve the native options menu, selection binding, and New chat behavior.

## 2. Verification

- [x] 2.1 Compare both controls at matched viewports in Google Chrome and the Linux Wails/WebKitGTK path. Include the minimum desktop width, the largest text setting, and a long agent name.
- [x] 2.2 Verify keyboard focus, agent selection, and chat creation in both clients, then run the frontend build and relevant UI tests.
- [x] 2.3 Verify the closed selector has no outline after a mouse selection, retains a keyboard underline, and the Chats sidebar has no selected edge stripes.
