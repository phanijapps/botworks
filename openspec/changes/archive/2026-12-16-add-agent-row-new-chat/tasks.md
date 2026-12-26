---
id: openspec.changes.archive.2026-12-16-add-agent-row-new-chat.tasks
title: Add agent row new chat — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Add the trailing plus beside each eligible agent's disclosure button.
tags: [openspec, chat, session, wails]
updated: 2026-12-19
---
# Tasks

## 1. Chats pane

- [x] 1.1 Add the trailing plus beside each eligible agent's disclosure button. Cover hover, keyboard focus, touch, long labels, and the distinction between opening history and starting a chat in `agent-chats.spec.ts`.
- [x] 1.2 Route the plus through the shared launcher, with pending coordination, history expansion on success, and accessible failure recovery. Extend the session fixtures to assert the selected agent, exactly one create request while pending, no automatic send, preservation of the current view on failure or superseded navigation, and unchanged New chat chooser behavior.

## 2. Verification

- [x] 2.1 Run the frontend check and focused Playwright tests. Check the row in Chromium and Wails WebKit, including the narrow drawer, keyboard focus, and High Contrast.

## 3. Agent row polish

- [x] 3.1 Move the hover and selected backgrounds to the shared row, inset the plus, and remove the agent-row chevron. Verify the shared background, layout stability, independent focus, and launch versus disclosure in Chromium and Wails WebKit.
