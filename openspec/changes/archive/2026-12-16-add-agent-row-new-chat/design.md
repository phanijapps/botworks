---
id: openspec.changes.archive.2026-12-16-add-agent-row-new-chat.design
title: Add agent row new chat — design
type: change
area: openspec
status: archived
summary: The Chats sidebar already separates agent history from session creation.
tags: [openspec, chat, session, wails]
updated: 2026-12-19
---
# Design

## Context

The Chats sidebar already separates agent history from session creation. Agent rows toggle history. The New chat chooser calls the sidebar's shared launcher, which delegates to the app's session creation path. The same sidebar serves the docked web and Wails panes and the narrow navigation drawer.

## Goals

- Keep the new action stable beside the existing history toggle across layouts and input methods.
- Share the existing session launch flow, request guard, and navigation checks.

## Decisions

- Use sibling buttons. Keep the agent label and avatar in the disclosure button. Set the hover, focus, and selected surfaces on the shared rounded row and reserve a trailing slot for the inset plus. Use the existing icon-button sizing, semantic colors, and independent focus rings. Indented history and the accessible expanded state communicate the disclosure. The button's accessible name is “New chat with {agent}”, including the handle when display names collide.
- Reveal the action on hover or focus within the row on hover-capable devices. Keep it visible when hover is unavailable or the primary pointer is coarse. Keep the hidden action keyboard reachable and disable pointer interaction while visually hidden.
- Pass the row's agent directly to the same launcher used by the chooser. Share the pending state across both entry points. Keep the existing navigation guard when an editor has unsaved changes or the user navigates during creation.
- On success, expand the owning agent and keep the app's existing focus handoff to the conversation. When a launch fails, keep the drawer open if it was open, surface the creation error through an accessible alert in the current view, and recover focus to the originating control when it still exists. Keep history expansion as it was on failure.

## Risks and tradeoffs

- The fixed trailing slot reduces space for long names. Keep the label and description truncated inside their own column and test the narrow drawer.
- Keyboard focus can be lost while creation is pending or when the launcher closes the picker. Test focus recovery for both entry points and preserve intentional focus changes by the user.
