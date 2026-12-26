---
id: openspec.changes.archive.2026-12-13-desktop-shell-polish.specs.workspace-appearance.spec
title: Workspace appearance — spec
type: change
area: openspec
status: archived
summary: Give users a consistent workspace with font and text-size choices shared by the browser and desktop app using the same Karta home.
tags: [openspec, desktop, frontend]
updated: 2026-12-14
---
# Workspace Appearance

## Purpose

Give users a consistent workspace with font and text-size choices shared by the browser and desktop app using the same Karta home.

## ADDED Requirements

### Requirement: Select a workspace font

Settings → Appearance SHALL offer Inter, System UI, Plus Jakarta Sans, IBM Plex Sans and Geist. Inter SHALL be the default. The selected face SHALL apply across the workspace while code, commands and YAML use the shared monospace face.

#### Scenario: Change font

- **WHEN** a user selects a font by mouse or keyboard
- **THEN** the workspace and the picker SHALL reflect the new choice without a reload
- **AND** existing theme and mode selections SHALL stay in effect

#### Scenario: Open without internet access

- **WHEN** an installation is offline and loads a bundled font
- **THEN** the face SHALL load locally
- **AND** text SHALL remain readable using system fallbacks while loading or if a face or glyph is unavailable

### Requirement: Select a workspace font size

Settings → Appearance SHALL offer Small, Default, Large and Extra large font sizes. Default SHALL preserve the baseline type scale.

#### Scenario: Change font size

- **WHEN** the user selects a font size
- **THEN** headings, controls, body text, metadata and monospace text SHALL resize without a reload
- **AND** the font family, palette, mode and preferred panel widths SHALL stay selected
- **AND** labels and actions SHALL remain reachable at the desktop minimum size

### Requirement: Persist UI preferences by section

The daemon SHALL store appearance and layout separately under `~/.zbot/ui/` as `appearance.yaml` and `layout.yaml`. Typed JSON GET and PUT endpoints SHALL expose each section to clients. The existing aggregate UI preferences API SHALL remain available.

#### Scenario: Open older preferences or reset appearance

- **WHEN** a preference document has no font setting or the user resets appearance
- **THEN** Karta SHALL display Inter and use the Default size for absent or reset values
- **AND** resetting appearance SHALL preserve saved layout preferences

#### Scenario: Upgrade an existing installation

- **WHEN** the daemon starts with preferences in `~/.zbot/config/ui.yaml`
- **THEN** it SHALL migrate existing appearance and layout values into the section files and preserve the write ordering used to reject stale requests
- **AND** restarting or retrying migration after interruption SHALL preserve any committed section preferences and keep the original file available for recovery

#### Scenario: Save independently from two clients

- **WHEN** browser and desktop clients using the same home save different sections
- **THEN** each accepted update SHALL change only its section
- **AND** a stale update to the same section SHALL be rejected
- **AND** reloading either client SHALL restore the saved settings

#### Scenario: Read a font from a newer client

- **WHEN** a client reads an unfamiliar but valid font identifier
- **THEN** the client SHALL display Inter and preserve the stored identifier through unrelated layout or appearance saves
- **AND** an explicit font choice or appearance reset SHALL replace the preserved value

### Requirement: Apply consistent workspace typography and controls

Workspace surfaces SHALL follow one type hierarchy and a common spacing rhythm. Controls that serve the same purpose SHALL share sizing and interaction states across screens and themes.

#### Scenario: Navigate with keyboard and pointer

- **WHEN** a user moves through navigation, tabs, lists and form controls with the keyboard or pointer
- **THEN** hover SHALL use a subtle background change with a 120–150 ms ease transition
- **AND** selected navigation items, tabs and list rows SHALL have a persistent treatment distinguishable from both hover and the default state in Light and Dark
- **AND** keyboard focus SHALL have a visible, contrasting ring on every interactive control, including selected controls
- **AND** an ordinary pointer click SHALL avoid the keyboard focus ring where the browser's focus-visible behavior allows it
- **AND** reduced-motion preferences SHALL suppress decorative transitions

#### Scenario: Compare controls across screens

- **WHEN** a user moves among Chats, Agents, Schedules, Memory and Settings
- **THEN** equivalent headings, labels, captions and controls SHALL follow the same visual hierarchy
- **AND** compact controls SHALL use a 32 px baseline and standard controls a 36–40 px baseline at default zoom, with room to grow for longer labels and larger text
- **AND** scrollable regions SHALL remain discoverable and operable with the keyboard, pointer and native scroll behavior

### Requirement: Keep the workspace usable during resizing

The workspace SHALL adapt to the space available inside the window. Existing navigation, conversations, agent creation and editing, schedules, memory and settings SHALL stay reachable through their established flows.

#### Scenario: Resize or enlarge text

- **WHEN** the user resizes to the 960 × 640 desktop minimum or enlarges text in the browser
- **THEN** the workspace SHALL avoid whole-page horizontal overflow and clipped controls
- **AND** panels that no longer fit SHALL remain available through the existing rail or drawer modes
- **AND** New agent SHALL keep its focused field and footer reachable, with an independently scrollable body when needed
