---
id: openspec.changes.archive.2026-12-13-ward-lifecycle.specs.ward-lifecycle.spec
title: Ward lifecycle — spec
type: change
area: openspec
status: archived
summary: Stable ward locations and identity across creation, adoption, moves, and relinking.
tags: [openspec, wards, session, frontend]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Stable ward locations and identity across creation, adoption, moves, and relinking.

## ADDED Requirements

### Requirement: Register and relocate a ward

Karta SHALL associate a stable ID and existing ward name with an absolute folder in the daemon's ward registry.

#### Scenario: Create or adopt a folder

- **WHEN** the user confirms a new ward at the default or chosen location, or adopts an existing directory
- **THEN** Karta creates its ward metadata, keeps existing files intact, and makes the ward available for assignment

#### Scenario: Recover an externally moved ward

- **WHEN** a registered ward folder is missing or its identity does not match
- **THEN** Karta shows it as orphaned and preserves its session associations
- **AND** the user can relink by selecting a folder with that ward ID

#### Scenario: Move within Karta

- **WHEN** the user moves an idle ward to an unoccupied location
- **THEN** Karta moves the folder and updates the stored path while preserving its identity and sessions
- **AND** it rejects unsafe, occupied, or unavailable targets without overwriting user data
