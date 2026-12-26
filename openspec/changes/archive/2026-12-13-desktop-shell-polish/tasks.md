---
id: openspec.changes.archive.2026-12-13-desktop-shell-polish.tasks
title: Desktop shell polish — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Replace the startup maximize call with the normal, resizable 1280 × 800 native window and 960 × 640 minimum.
tags: [openspec, memory, chat, contract]
updated: 2026-12-14
---
# Tasks

## 1. Wails window

- [x] 1.1 Replace the startup maximize call with the normal, resizable 1280 × 800 native window and 960 × 640 minimum. Update `desktop/AGENTS.md` and verify startup, native title bar, sizing, move, maximize or zoom, restore, and shutdown by launching the real Wails binary.
- [x] 1.2 Verify the workspace stays reachable at the actual default and minimum webview sizes and on a scaled display. Extend desktop coverage for window bounds where the platform exposes them and record direct checks for Linux, macOS and Windows, identifying any untested platform explicitly.

## 2. UI preferences and typography settings

- [x] 2.1 Define typed Appearance and Layout JSON endpoints and optional font family and size fields in the contract. Run `task codegen` and verify aggregate API compatibility through contract tests.
- [x] 2.2 Split YAML persistence under `~/.zbot/ui/` and migrate legacy preference values and ordering. Update the constitution and package documentation. Verify crash and retry behavior, stale writes to a section, and independent writes from two clients to different sections.
- [x] 2.3 Wire section-level restore, save and reset into Svelte. Verify unknown valid identifiers survive unrelated saves, racing UI selections survive preference loads, and resetting Appearance preserves Layout.
- [x] 2.4 Bundle the four non-system faces with license notices and add both Settings → Appearance selectors. Verify the face resolves offline, font and size apply without reload and persist across reload and desktop restart, and all four text sizes keep controls reachable at the desktop minimum.

## 3. Shared styles and workspace polish

- [x] 3.1 Add shared typography, rhythm, control size and interaction roles in the existing stylesheet and apply them through shared control rules. Verify representative typography, 32 px compact and 36–40 px standard controls, and aligned icons and labels with long text.
- [x] 3.2 Apply the shared rules to Chats, the composer and navigation, Agents and New agent, Schedules, Memory and Settings. Verify default, 120–150 ms ease hover, persistent selection and keyboard focus in Light and Dark, plus reduced motion and keyboard scrolling. Check that ordinary pointer clicks leave controls visually clean and that selected controls still show keyboard focus.
- [x] 3.3 Verify panel and dialog reflow at the desktop minimum and in the browser at narrow widths and increased text size. Preserve the native WebKit hit-target regression for the New agent dialog and verify that its footer stays reachable with Advanced expanded.

## 4. Integrated verification

- [x] 4.1 Run `task verify`, `task check:frontend`, `task test:frontend`, `task build:desktop` and `task test:desktop`. Smoke-test existing routes, sidecar lifecycle, Quick Chat, agent creation, schedules and memory in the rebuilt app. Record font payload and platform coverage and complete the repository review.
