---
id: openspec.changes.archive.2026-12-14-refine-agent-chat-layout-and-return.tasks
title: Refine agent chat layout and return — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Remove Run details from dedicated agent chats while preserving unassigned research behavior, terminal notices, and Work history.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-19
---
# Tasks

## 1. Chat layout

- [x] 1.1 Remove Run details from dedicated agent chats while preserving unassigned research behavior, terminal notices, and Work history. Verify any removed helpers have no other callers.
- [x] 1.2 Move agent context and Configure into the chat status bar. Derive ward, model, and memory labels from the existing session and agent state. Check overflow, keyboard access, focus, and themes.
- [x] 1.3 Center the ready-empty welcome prompt in the usable transcript. Cover the first send, active work, populated history, loading, unavailable agents, and short window or large text.

## 2. Configure return and verification

- [x] 2.1 Add an App-owned chat editor route and exact return path. Cover Back, Cancel, dirty form handling, successful and failed save, reload, browser history, deletion, and directory-origin behavior.
- [x] 2.2 Verify two chats for the same agent, retained draft and model override, focus and scroll restoration, and a run active during Configure. Verify the rendered layout in Chromium and Wails/WebKit and run impacted regression checks.
