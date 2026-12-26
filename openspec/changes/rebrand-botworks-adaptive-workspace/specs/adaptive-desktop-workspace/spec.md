---
id: openspec.changes.rebrand-botworks-adaptive-workspace.specs.adaptive-desktop-workspace.spec
title: Adaptive desktop workspace — spec
type: change
area: openspec
status: active
summary: Provide reversible compact and expanded workspace modes for a single ongoing conversation in web and native desktop clients, with native window controls and live run monitoring.
tags: [openspec, timeline, contract, desktop]
updated: 2026-12-19
---
# Spec Delta

## Purpose

Provide reversible compact and expanded workspace modes for a single ongoing conversation in web and native desktop clients, with native window controls and live run monitoring.

## ADDED Requirements

### Requirement: Workspace modes preserve the live conversation
Botworks SHALL offer Pocket, Focus, Workbench and Monitor using the approved visual reference. A mode change SHALL preserve the active conversation, draft, model override, transcript position, timeline subscription, ongoing execution, context reading and inspector preference.

#### Scenario: Contract a conversation and expand it again
- **WHEN** the user contracts Workbench to Focus and Pocket, then expands back to Workbench
- **THEN** the same conversation and draft remain available without a duplicate run or timeline subscription
- **AND** the previously selected inspector tab and scroll position are restored

#### Scenario: Open the workspace in a browser
- **WHEN** a browser user selects a supported mode
- **THEN** the shared content uses the corresponding compact or expanded layout within the viewport
- **AND** the browser does not claim to control the native OS window

### Requirement: Desktop modes operate on the real native window
The native client SHALL use a frameless Botworks title bar with draggable regions and accessible window controls. It SHALL support Pocket 450 × 104, Focus 560 × 680, Workbench 1280 × 740 and Monitor 390 × 210 logical pixels when the display can accommodate them.

#### Scenario: Restore a resized Workbench
- **WHEN** a native user resizes Workbench and contracts to another mode
- **THEN** expanding restores the remembered Workbench dimensions and position within the available screen area
- **AND** the resize and mode actions preserve the active conversation

#### Scenario: Drag, resize or close a window
- **WHEN** the user invokes a native window operation
- **THEN** the native shell performs it with accessible controls and normal operating-system behavior
- **AND** the primary window's lifecycle continues to own the product daemon

#### Scenario: Reduced motion or small display
- **WHEN** reduced motion is enabled or nominal bounds exceed the available screen area
- **THEN** the mode fits available bounds and displays its complete usable controls without unnecessary transition motion

### Requirement: Monitor shows the current real run
The Monitor mode SHALL display the agent and reported execution activity, use measurable progress only when provided, and expose existing exact-run cancellation and return actions.

#### Scenario: Contract a running agent
- **WHEN** a user chooses Monitor while an agent is executing
- **THEN** the compact monitor shows the relevant agent and current execution state
- **AND** pinning is an explicit native preference and the run continues without interruption

#### Scenario: A monitored execution completes
- **WHEN** the observed execution becomes terminal
- **THEN** the monitor updates to its actual outcome and exposes the appropriate return or result action
- **AND** the window does not expand or steal focus automatically

### Requirement: Results may be viewed in a floating surface
Botworks SHALL allow a generated result to open in a floating view using the existing result data and actions. The native view SHALL be a child window and the web view SHALL be an in-page panel.

#### Scenario: Float an output during a conversation
- **WHEN** a user opens a saved result in a floating view
- **THEN** the view shows the exact saved result and offers a route back to its generating conversation
- **AND** closing the floating view leaves the primary conversation and daemon running
