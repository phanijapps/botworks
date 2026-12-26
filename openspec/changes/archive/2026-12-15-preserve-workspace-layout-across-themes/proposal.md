---
id: openspec.changes.archive.2026-12-15-preserve-workspace-layout-across-themes.proposal
title: Preserve workspace layout across themes — proposal
type: change
area: openspec
status: archived
summary: Switching from Signature Light to Warm Paper changes both the palette and the workspace.
tags: [openspec, chat, svelte, desktop]
updated: 2026-12-19
---
# Preserve the workspace layout across themes

## Why

Switching from Signature Light to Warm Paper changes both the palette and the workspace. At a 1400 × 870 browser viewport with the same saved panel widths, Signature has a 42 px full-width header and grid tracks of 296 / 849 / 255 px. Warm Paper removes the header and changes the tracks to 372 / 773 / 255 px. It also hides the Work label and removes the result card's serif heading and prominent metrics. The theme picker behaves like a layout switch because the reskin's structure is conditional on the Signature theme ID.

The workspace approved in the [reskin reference (`../reskin-workspace-and-parameterize-brand/mockup/approved-reference.png`) should be the normal Karta interface in the browser and Wails. A theme should change how that workspace is colored and how its states are distinguished.

## What changes

- Use the approved header, navigation, conversation measure, model toolbar, composer, result hierarchy, and Work and Context controls with every palette. Derive responsive changes from available space and user layout preferences.
- Give each existing palette complete color mappings for the redesigned regions. Preserve Signature's approved appearance, Warm Paper's warm neutrals and evergreen accent, and the characteristic colors of the existing themes.
- Keep current theme IDs, light and dark choices, System behavior, fonts, and saved layout widths. A theme change preserves the current route, scrolling, draft, model selection, and panel state.
- Add a regression that switches themes on a populated conversation and compares the structure before and after. Cover the live change, reload, narrow widths, High Contrast, and desktop WebKit.

## Capabilities

### New capabilities

- `workspace-theme-independence` defines which workspace properties remain stable as a theme changes and how themes supply complete region palettes.

### Modified capabilities

None. This follow-up depends on the implemented `reskin-workspace-and-parameterize-brand` change. Archive the reskin first if both changes are later archived together.

## Impact

Svelte workspace, navigation, chat composer, card renderer, theme registry, Appearance previews, and frontend and WebKit verification. The appearance preference API, storage format, rebrand mechanism, native window controls, and conversation behavior remain compatible.
