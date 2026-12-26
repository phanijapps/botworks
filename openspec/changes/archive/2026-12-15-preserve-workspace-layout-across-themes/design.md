---
id: openspec.changes.archive.2026-12-15-preserve-workspace-layout-across-themes.design
title: Preserve workspace layout across themes — design
type: change
area: openspec
status: archived
summary: One workspace structure.
tags: [openspec, chat, session, wails]
updated: 2026-12-19
---
# Design

## Decisions

**One workspace structure.** Render the full-width brand band and its layout reservation once. Use the shared 82 px expanded destination rail and the approved conversation measure. Keep the model picker placement, Work or Context label where the width allows it, sidebar selection shape, composer geometry, and result card layout in the owning components. Remove theme-ID branches that select markup, width, typography, spacing, responsive behavior, or control visibility. Keep the existing native window chrome.

**Complete palettes.** Resolve the same set of color roles for every supported theme and scheme. Add default mappings from the theme's existing neutral, accent, and status roles. Signature can override individual roles to reproduce the approved colors. Theme options can give the top band, rail, chat list, reading canvas, composer, Work pane, and result header independent colors. Existing themes retain their color identities and use contrast-checked foreground pairs on each surface. High Contrast keeps strong boundaries and accessible focus. Charts retain labeled data and their existing interaction models.

**Theme changes keep the workspace mounted.** A theme selection updates appearance roles and persists through the current appearance preference section. It leaves layout preferences, current route, transcript nodes, active model, draft, scroll, and open panel or drawer state in place. A theme or OS scheme change does not restart the session stream. Explicit font family or size changes can still reflow content, and a viewport resize can still change docking.

**First paint and fallbacks share the same structure.** Startup, delayed preference reads, offline operation, and unknown theme IDs all display the approved shell. Use the existing supported default and unknown-ID fallback palette. Preserve unrecognized saved IDs until a user selects another theme. Resolve and replace complete role values on every switch so a prior theme's colors cannot leak into the next one. Keep the first-paint fallback aligned with the resolved registry.

## Verification

- Fix the viewport, prior panel preferences, font family and size, session, and fixture content. At the reference width, verify the header, rail, conversation column, result structure, Work label, and composer before and after switching Signature → Warm Paper → Graphite → High Contrast → Signature. Compare geometry and the visible controls as well as the colors. Verify the focused theme radio remains usable through each update.
- Measure all installed palettes in both schemes. Spot-check alternate palette renders for dark navigation, content legibility, selected rows, source disclosures, charts, galleries, and focused controls. Test OS scheme changes, reload with an alternate palette already saved, and a missing or unrecognized preference. Keep Signature's light and dark renders against the approved baseline.
- Exercise a narrow Work drawer, a user-resized panel, an active chat with a draft/model override, a running turn, and a historical card. Verify no page-level overflow, panel reset, lost draft, scroll jump, focus regression, or duplicate event stream.
- Verify actual Chromium behavior and Wails WebKit. Include a guard that detects a new component-level theme-ID condition for layout or controls, alongside role completeness and contrast checks.

## Implemented palette review

The [palette board](review/palettes.jpg) shows the same fixture conversation in all 16 theme and scheme combinations at 1400 × 870. The brand band stays 42 px high and the navigation, conversation, and Work tracks stay at 296, 849, and 255 px. The browser regression also changes palette repeatedly while preserving a model override, draft, scroll position, and the mounted card. The WebKit regression preserves the current carousel slide across the same appearance switch.


## Workspace edge treatment

Standard palettes distinguish adjoining panes and cards by their surface colors. Decorative panel and card borders stay transparent. A small grip stays visible at rest and the full resize line appears on hover, keyboard focus, or drag. New chat and the inspector toggle use a fill. The text input keeps a quieter boundary that meets 3:1 contrast, along with its existing focus ring. High Contrast retains visible resting boundaries.

The sidebar toggle sits at the leading edge of the workspace header with an 8 px inset. The chat title continues to align with the reading column independently of the toggle and the available pane width.
