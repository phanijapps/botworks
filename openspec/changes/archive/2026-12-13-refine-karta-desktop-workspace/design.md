---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.design
title: Refine karta desktop workspace — design
type: change
area: openspec
status: archived
summary: The desktop brief is the source for this proposal.
tags: [openspec, memory, providers, chat]
updated: 2026-12-14
---
# Design

## Context

The [desktop brief (`../../../docs/design-docs/karta-desktop-design-brief.md`) is the source for this proposal. The frozen [Chats](reference/chats.png) and [New Agent](reference/new-agent.png) mockups show the intended hierarchy and density. Chrome rendered mock window controls for the preview. Wails supplies the real window decorations. The New chat control opens the agent chooser from anywhere on the button. Choosing an agent creates the conversation immediately.

## Goals

Make the answer and composer the focus of Chats. Keep agent identity recognizable across screens. Give administration views consistent layouts, accessible controls, and clear recovery from failure.

## Decisions

1. **Chats first.** Reuse the app-owned shell and breakpoints. Use three neutral surfaces, a shared transcript and composer width, and one compact conversation toolbar. Keep the four top-level destinations, Quick Chat, agent history, existing shortcuts, and the Work and Context tabs. At narrow widths put secondary toolbar actions into overflow and let the inspector become a drawer.
2. **Use existing run identity.** Open Work from the associated turn using the session's existing execution and event data. Keep the transcript position and show unavailable details explicitly. Preserve current run controls and SSE behavior.
3. **Reuse the agent form model.** Use the same identity-first field order in Create and Configure. Keep the preview based on the draft that will be submitted. An editable file name identifies the agent. Existing identifiers are preserved when editing display labels.
4. **Reuse the administrative primitives.** Apply the same page header, list, and empty/error conventions across Agents, Schedules, and Memory. Share the modal mechanics with Schedules. Keep schedule cadence and optional assignments on the existing contract. Use the daemon's `next_fire` as the authoritative value and label the displayed time zone. Keep custom or previously saved cron expressions editable.
5. **Use the current Settings route and preferences.** The blocking composer action opens Providers directly when configuration is needed. Group appearance controls while preserving the current theme registry, daemon-owned preferences, font choices, and model metadata refresh behavior.
6. **Keep the mockups testable across themes.** Use semantic tokens for surfaces, type, interaction, and run state. Initial comparisons use Graphite light and dark, then Warm Paper, Midnight Indigo, and High Contrast. Maintain the 36 px Chats controls at default text size, visible keyboard focus, and neutral sidebar selection against hover.

## Risks and verification

The existing split layout allows both panes to take space from the conversation. Verify at 1280 × 800 and 960 × 640 in Chrome and Linux Wails/WebKitGTK, at 390 px browser width, and at the largest supported UI text size. Inspect offline, loading, populated, empty, error, completed, interrupted, and failed-delegation states with labeled fixtures. Exercise keyboard navigation through each dialog and confirm focus restoration. Use the existing API and storage with no migration. Any new endpoint or scheduler behavior would require a separate contract change.
