---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.tasks
title: Refine karta desktop workspace — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Align navigation, chat history, toolbar, and the single-action New chat chooser to the Chats mockup.
tags: [openspec, memory, providers, chat]
updated: 2026-12-14
---
# Tasks

## 1. Chats and run inspection

- [x] 1.1 Align navigation, chat history, toolbar, and the single-action New chat chooser to the Chats mockup. Preserve Quick Chat, keyboard access, neutral selection, resize, and saved pane preferences.
- [x] 1.2 Simplify transcript and composer styling. Add actionable configured, unconfigured, and unavailable model states without changing message or run behavior.
- [x] 1.3 Link recorded turns to the existing Work inspector. Verify a failed delegation, focus restoration, and transcript scroll retention.
- [x] 1.4 Review no-model, ordinary-chat, and failed-delegation fixtures in Chrome and Linux Wails at the standard and minimum desktop sizes.

## 2. Agents

- [x] 2.1 Update the directory with stable marks, readable purposes, Chat and Configure actions, and retryable roster errors.
- [x] 2.2 Align Create and Configure to the New Agent mockup. Keep identity, field errors, advanced fields, draft YAML, and the footer usable with long names and large text.

## 3. Schedules, Memory, and Settings

- [x] 3.1 Fix schedule create/edit agent and model payloads, history routing, modal focus, and list/delete error states. Add regression coverage for those reported defects.
- [x] 3.2 Use the shared layout for cadence, next run, and last outcome. Preserve existing custom schedules and skip/catch-up policies.
- [x] 3.3 Bring Memory search, result provenance, and distinct feedback states into the shared page layout. Fix light-mode search contrast.
- [x] 3.4 Simplify Appearance and diagnostics. Verify existing preferences persist and the composer links into Providers.

## 4. Release verification

- [x] 4.1 Capture Chats and New Agent against the checked-in visual references. Review every changed surface in Graphite light and dark, Warm Paper, Midnight Indigo, and High Contrast.
- [x] 4.2 Verify Wails and Chrome at 1280 × 800 and 960 × 640, and Chrome at 390 px wide. Include keyboard-only flows, the largest text setting, long names, and loading, empty, failure, and interrupted states.
- [x] 4.3 Run the repository's frontend, desktop, and applicable verification checks and obtain the required review.
