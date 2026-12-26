---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.specs.memory-and-preferences-workspace.spec
title: Memory and preferences workspace — spec
type: change
area: openspec
status: archived
summary: Make Memory and Settings easy to scan with clear entry points, consistent layout, and access to technical detail.
tags: [openspec, memory, providers, frontend]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Make Memory and Settings easy to scan with clear entry points, consistent layout, and access to technical detail.

## ADDED Requirements

### Requirement: Search and provenance in Memory

Memory SHALL lead with visibly labeled search, preserve Records and Connections, and give result content and accessible source links precedence over retrieval diagnostics.

#### Scenario: Find a known memory

- **WHEN** a query returns stored records
- **THEN** each result presents its content, type, timestamp, and available source, with match explanation and confidence on demand

#### Scenario: Search and recover across themes

- **WHEN** the user searches under light, dark, or High Contrast appearance
- **THEN** search text and guidance remain legible, and loading, no matches, and unavailable states are distinct

### Requirement: Appearance and providers in Settings

Settings SHALL present compact appearance controls and a preview while preserving immediate application and daemon persistence. Provider setup SHALL be reachable from Settings and from a blocked composer.

#### Scenario: Change appearance and reopen Karta

- **WHEN** a user changes font, text size, theme, or color scheme
- **THEN** the preview and workspace reflect the change immediately and the same preference applies after reload

#### Scenario: Inspect diagnostics

- **WHEN** the user opens diagnostics or agent-related preferences
- **THEN** read-only diagnostics are clearly presented as such, existing provider operations remain available, and agent management links to the Agents directory
