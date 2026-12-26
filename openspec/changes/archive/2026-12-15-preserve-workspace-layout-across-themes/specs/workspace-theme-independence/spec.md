---
id: openspec.changes.archive.2026-12-15-preserve-workspace-layout-across-themes.specs.workspace-theme-independence.spec
title: Workspace theme independence — spec
type: change
area: openspec
status: archived
summary: Preserve the approved Karta workspace while letting people select different palettes in the browser and desktop client.
tags: [openspec, chat, session, desktop]
updated: 2026-12-19
---
# Spec Delta

## Purpose

Preserve the approved Karta workspace while letting people select different palettes in the browser and desktop client.

## ADDED Requirements

### Requirement: Palette changes preserve the approved workspace
Karta SHALL render the approved workspace structure for every supported theme and scheme. Palette changes SHALL preserve the header, navigation arrangement, conversation width rules, model toolbar, composer, result hierarchy, and Work and Context controls.

#### Scenario: Switch themes in a populated conversation
- **WHEN** the user chooses another palette with the viewport, typography, and layout preferences fixed
- **THEN** workspace geometry, result presentation, and available controls stay consistent
- **AND** the visible colors update to the selected palette

#### Scenario: Open with a saved alternate theme
- **WHEN** a browser or desktop client starts with a saved alternate palette, with unavailable preferences, or with an unrecognized theme ID
- **THEN** the approved workspace renders with the chosen or fallback palette
- **AND** an unrecognized saved ID remains stored until the user selects another theme

### Requirement: A theme supplies all workspace color roles
Karta SHALL supply complete, accessible color roles for the header, navigation, chat list, reading surface, composer, Work pane, result cards, and relevant states in every installed theme and scheme.

#### Scenario: Switch from Signature to High Contrast
- **WHEN** the user switches to High Contrast and opens a saved result
- **THEN** the card retains its heading, measurements, and controls with legible contrast and visible focus
- **AND** colors from the previous theme do not persist in the card or shell

### Requirement: Appearance updates preserve the active conversation
A color theme or scheme change SHALL keep the active conversation mounted and preserve the current draft, scroll position, effective model, and layout preferences.

#### Scenario: Switch scheme with an active conversation
- **WHEN** the scheme changes during a conversation that has a draft, an open inspector, or a running response
- **THEN** the same conversation, draft, inspector state, and response remain available without reopening the session stream

#### Scenario: Choose an alternate palette at a narrow width
- **WHEN** the user changes theme at a width where Work opens as a drawer
- **THEN** Work remains available as a drawer, existing sizing behavior still applies, and the page does not overflow horizontally
