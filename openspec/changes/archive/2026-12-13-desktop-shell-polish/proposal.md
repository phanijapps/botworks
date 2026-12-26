---
id: openspec.changes.archive.2026-12-13-desktop-shell-polish.proposal
title: Desktop shell polish — proposal
type: change
area: openspec
status: archived
summary: Karta currently maximizes on launch, which makes the app feel like a full-screen surface inside the desktop frame.
tags: [openspec, memory, chat, contract]
updated: 2026-12-14
---
# UI/UX Polish & Desktop Shell Refactor

## Why

Karta currently maximizes on launch, which makes the app feel like a full-screen surface inside the desktop frame. The Svelte app has shared design tokens, but typography, control sizing and interaction states still vary across screens, and users have no font choice.

## What Changes

- Open Karta as a centered, resizable native window. Default to 1280 × 800 with a 960 × 640 minimum on displays that can accommodate it. Use the platform title bar and window controls.
- Add **Font** and **Font size** under Settings → Appearance. Offer Inter, System UI, Plus Jakarta Sans, IBM Plex Sans and Geist. Offer Small, Default, Large and Extra large sizes. Apply both immediately.
- Store UI preferences by section under `~/.zbot/ui/`, starting with `appearance.yaml` and `layout.yaml`. Expose those sections through typed JSON UI APIs and migrate existing preferences automatically.
- Refine typography, spacing, control sizing, alignment, selected and focus states, and scrollbars across the existing workspace using shared tokens. Use Discord, Slack, Claude Desktop, ChatGPT and Hermes as references for density and interaction quality.
- Verify the polish in the browser and the real Wails window, including at the new minimum size. Preserve existing routes, application flows and desktop bindings.

## Capabilities

### New Capabilities

- `desktop-window` covers startup bounds, native window controls and resizing.
- `workspace-appearance` covers the font choice, shared visual rules and responsive behavior.

### Modified Capabilities

The current main spec tree is empty. This change adds two specs.

## Impact

The change touches the Wails window configuration, Svelte styles, Settings → Appearance and the daemon's UI preferences store. It extends the UI preferences contract with font and size fields and section endpoints, and bundles font assets for offline use. The sidecar lifecycle and chat, agent, schedule and memory APIs stay in current use.
