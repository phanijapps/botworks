---
id: openspec.changes.archive.2026-12-13-karta-agent-creation.tasks
title: Karta agent creation — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Build the roster and agent details from the existing agent API.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-14
---
# Tasks

## 1. Agents

- [x] 1.1 Build the roster and agent details from the existing agent API. Verify that each roster row opens the correct details and offers Chat and Configure.
- [x] 1.2 Build the approved creation dialog and reuse the existing create client. Verify name validation, save, Advanced values, error recovery and keyboard cancellation. Compare the preview with the saved YAML for a multiline system prompt, submitted defaults and explicit empty lists.
- [x] 1.3 Compare the running Agents page and creator with the approved mockups. Verify the roster layout, dialog hierarchy and destination-only sidebar, with Chats reachable from Agents.

## 2. Chats

- [x] 2.1 Add the session owner to the create contract and populate the existing response field. Regenerate clients and verify persistence across daemon restart with contract tests.
- [x] 2.2 Add Schedules and Memory to the main sidebar. Verify both open their existing screens, with the second sidebar shown only in Chats.
- [x] 2.3 Add the Chats sidebar and nested conversation rows. Verify new chat, resume, existing unassigned conversations and a model-selected Quick Chat send.

## 3. Theme extension

- [x] 3.1 Derive local theme IDs from the registry and use shared color roles in all refreshed screens. Verify that a newly registered test palette appears in Settings and applies in Light, Dark and System without edits to individual screens.
- [x] 3.2 Verify that the YAML preview uses the contrast-tested field and text roles in both modes and passes the no-literal-color check.
- [x] 3.3 Keep the saved theme slug separate from the rendered fallback. Verify that an unknown slug survives layout and mode saves, and that selecting a known theme or resetting replaces it.

## 4. Integration

- [x] 4.1 Verify all three screens in the browser and desktop webview. Run the repository review and `task verify` after the final edit.

## 5. Simplify Chats and agent configuration

- [x] 5.1 Remove the Wards destination, ward controls, and New Research action from the UI. Keep existing conversations reachable by agent or under Other chats. Keep stored agent bindings when saving agent edits.
- [x] 5.2 Verify browser and desktop behavior, including visible pointer targets and focus in the New agent dialog, and serve the rebuilt UI.
