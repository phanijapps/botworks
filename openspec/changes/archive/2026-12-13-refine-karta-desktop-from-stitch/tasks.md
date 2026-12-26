---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-from-stitch.tasks
title: Refine karta desktop from stitch — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Refine the shared type, spacing, and interaction styles, and evaluate the Warm Paper color roles.
tags: [openspec, memory, wards, skills]
updated: 2026-12-14
---
# Tasks

## 1. Shared styles and conversation workspace

- [x] 1.1 Refine the shared type, spacing, and interaction styles, and evaluate the Warm Paper color roles. Verify light and dark contrast, visible focus, and saved appearance and font-size preferences.
- [x] 1.2 Align the chat shortcuts, transcript, and composer. Verify New chat selection, session grouping, Quick Chat model selection, and long transcript content in Chromium and WebKit.
- [x] 1.3 Refine the Work inspector’s outcome, step, and delegation hierarchy. Verify turn-specific View work, drawer focus restoration, and live, completed, failed, and missing-metric examples.

## 2. Agents and New Agent

- [x] 2.1 Flatten the directory rows and align action placement. Verify eligible agent Chat, configuration, and Ward locations against existing fixture flows with long names and folder paths.
- [x] 2.2 Refine the location choices and destination preview. Verify configured default and custom locations, validation, and draft preservation when moving between steps.
- [x] 2.3 Refine the definition step and its persistent action footer. Verify both wizard steps at 960 × 640, including keyboard scrolling, AI drafting and error states, Alaya, advanced previews, and existing creation behavior.

## 3. Schedules, Memory, and Settings

- [x] 3.1 Align schedule and outcome data and reflow the existing actions. Verify populated, empty, and failed views and the History, Edit, and Delete flows.
- [x] 3.2 Refine the Memory Connections hierarchy and graph layout. Verify relationship and record navigation, missing results, and graph reflow at compact widths.
- [x] 3.3 Apply the shared styling to Skills and Add Provider. Verify installed and browse views, skill actions, and provider credential variants and validation at compact widths.

## 4. Integration

- [x] 4.1 Compare reviewed Playwright captures in light and dark at 1440 × 900 and 960 × 640, around the existing panel breakpoints, and in a narrower browser. Check larger text, focus, truncation, and visible actions across the covered screens.
- [x] 4.2 Run `task check:frontend`, `task test:frontend`, `task build:desktop`, `task test:desktop`, and `task verify`. Confirm the native window and the browser preserve routes, bindings, and persisted preferences.

## 5. Margin and model picker follow-up

- [x] 5.1 Align the title and chat reading column and tighten compact workspace gutters. Check the layout at 1440 × 900 and 960 × 640 with the inspector docked and in its drawer.
- [x] 5.2 Implement the shared header model picker and verify pointer and keyboard selection, Escape, focus, and provider identity in Chromium and WebKit.
- [x] 5.3 Build and verify the frontend and desktop app with the parity fixes.
