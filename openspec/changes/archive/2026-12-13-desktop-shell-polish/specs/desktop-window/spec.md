---
id: openspec.changes.archive.2026-12-13-desktop-shell-polish.specs.desktop-window.spec
title: Desktop window — spec
type: change
area: openspec
status: archived
summary: Give Karta a predictable native window that fits the display and keeps its controls available during launch and normal use.
tags: [openspec, desktop, frontend]
updated: 2026-12-14
---
# Desktop Window

## Purpose

Give Karta a predictable native window that fits the display and keeps its controls available during launch and normal use.

## ADDED Requirements

### Requirement: Launch in a standard desktop window

Karta SHALL request a centered, resizable window at 1280 × 800 logical pixels with a minimum size of 960 × 640. Initial bounds SHALL respect the available work area and the platform's placement rules.

#### Scenario: Launch on a display with room

- **WHEN** Karta launches on a display that can fit the default window
- **THEN** the window SHALL open at the default size in normal windowed mode
- **AND** it SHALL be centered where the platform permits explicit placement
- **AND** neither startup nor the switch from the startup page to the workspace SHALL maximize or enter fullscreen

#### Scenario: Launch on a small work area or scaled display

- **WHEN** the work area cannot fit the default bounds or the display uses non-default scaling
- **THEN** Karta SHALL use bounds the work area and platform can accommodate
- **AND** the title bar and window controls SHALL remain reachable

### Requirement: Use native window controls

The window SHALL use platform decorations and support platform-native move, resize, minimize, maximize or zoom, restore, and close where available. The workspace SHALL fit below the native chrome without a duplicate title bar.

#### Scenario: Resize and restore

- **WHEN** the user resizes to the minimum on a display that supports it, then maximizes and restores the window
- **THEN** the OS SHALL enforce the configured minimum and restore the preceding windowed bounds
- **AND** the workspace SHALL reflow without clipped navigation, window controls or inaccessible actions

#### Scenario: Start and close through the native shell

- **WHEN** the app starts, shows readiness or failure, transitions to the workspace, or closes
- **THEN** the native title bar and window controls SHALL remain available throughout
- **AND** the existing startup, daemon connection and shutdown behavior SHALL continue to work
