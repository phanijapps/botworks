---
id: openspec.changes.archive.2026-12-15-preserve-workspace-layout-across-themes.tasks
title: Preserve workspace layout across themes — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Record the Signature-to-Warm-Paper reproduction and add failing measurements for the header, rail, reading column, result hierarchy, and model and Work controls.
tags: [openspec, chat, desktop, wails]
updated: 2026-12-19
---
# Tasks

## 1. Reproduce and separate layout from palette

- [x] 1.1 Record the Signature-to-Warm-Paper reproduction and add failing measurements for the header, rail, reading column, result hierarchy, and model and Work controls.
- [x] 1.2 Move approved geometry and markup to the workspace, sidebar, composer, and result components. Remove theme-ID conditions from their structure and keep existing responsive and user resize behavior.

## 2. Map all themes to the workspace

- [x] 2.1 Define a complete shared role map and derive all installed palettes from it with explicit per-theme, per-scheme overrides. Keep the Signature reference and existing theme identities.
- [x] 2.2 Apply role mappings to the header, navigation, conversation, composer, results, inspector, and Appearance previews. Verify first-paint and unavailable preference fallbacks and eliminate stale roles on transition.
- [x] 2.3 Verify text, focus, status, selected states, card data, and control boundaries across light, dark, and High Contrast. Use boundaries that preserve layout geometry.

## 3. Verify behavior and prevent recurrence

- [x] 3.1 Verify warm, monochrome, and accessible palettes on the same populated view, including a switch back to Signature. Cover a saved alternate theme, unexpected theme ID, System change, and resized panels.
- [x] 3.2 Check draft, scroll, model, Work and Context, in-flight responses, and focus across palette changes. Check narrow drawer reflow and both browser and Wails WebKit.
- [x] 3.3 Add structural regression coverage that catches a layout change tied only to a palette, run the applicable frontend and desktop checks, and compare the rendered screens with the approved reference.

## 4. Soften decorative outlines

- [x] 4.1 Remove the bright outlines across the workspace while preserving resize and focus cues, the input boundary, and High Contrast.
- [x] 4.2 Align the sidebar toggle to the workspace edge at desktop and narrow widths while preserving the chat title alignment.
