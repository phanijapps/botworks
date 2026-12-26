---
id: openspec.changes.rebrand-botworks-adaptive-workspace.proposal
title: Rebrand botworks adaptive workspace — proposal
type: change
area: openspec
status: active
summary: The approved Botworks concept establishes a distinctive public identity and a compact, expandable workspace.
tags: [openspec, chat, desktop, wails]
updated: 2026-12-19
---
# Proposal

## Why

The approved Botworks concept establishes a distinctive public identity and a compact, expandable workspace. The user explicitly approved the rendered reference, including its minute spacing and proportions, for both the web and native desktop.

## What Changes

- Apply the approved Botworks icon, wordmark and display name through the existing brand manifest and generated resources.
- Use the frozen reference under `docs/design-docs/botworks-reference/` as the design authority for the default browser and native workspace. Match the measured geometry, typography, palette, visual hierarchy, component states and meaningful motion.
- Render a shared Workbench with a petrol title bar and rail, sage conversation index, paper conversation surface, amber primary action, Outputs and Log, and bottom composer with the inline model and live context meter.
- Add Wails frameless native chrome, Pocket, Focus, Workbench and Monitor window modes, optional pinning and floating result windows. Browser clients share the visual design and responsive content modes inside the viewport.
- Preserve the existing conversation, draft, selected model, run, result, keyboard controls, local data and appearance preferences through mode changes.
- Require same-engine reference comparisons and native WebKit review before accepting each slice.

## Capabilities

### New Capabilities

- `adaptive-desktop-workspace`: Shared workspace modes and native window operations, run monitor, floating result viewing and state preservation.

### Modified Capabilities

- `rebrand-product-presentation`: Use the approved Botworks display identity and exact source assets throughout owned presentation resources.
- `workspace-signature-theme`: Replace the prior signature visual reference with the approved Botworks palette, typography, dimensions and controls.
- `workspace-theme-independence`: Apply the newly approved workspace structure across existing palette choices while preserving user preferences and functionality.

## Impact

Brand manifest and asset generator, application shell, layout arithmetic, theme registry and tokens, navigation, chat and composer, inspector and existing result renderer, desktop Wails shell and its platform adapter, product documentation and test fixtures. Native-only controls require platform integration and accessibility verification. Existing daemon APIs and persistent identity remain compatible.
