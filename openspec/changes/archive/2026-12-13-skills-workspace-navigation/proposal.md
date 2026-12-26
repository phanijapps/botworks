---
id: openspec.changes.archive.2026-12-13-skills-workspace-navigation.proposal
title: Skills workspace navigation — proposal
type: change
area: openspec
status: archived
summary: Settings duplicates access to Agents and puts the Skills library beside configuration.
tags: [openspec, skills, contract, agent]
updated: 2026-12-14
---
## Why

Settings duplicates access to Agents and puts the Skills library beside configuration. Give each workspace destination a single, direct entry and simplify Skills to viewing and importing.

## What Changes

- Place Skills immediately after Agents in primary navigation. Remove both entries from Settings.
- Make installed skills available as a read-only library with an archive import action.

## Capabilities

### New Capabilities

- `skills-workspace-navigation` covers routing, skill viewing, and archive import in the workspace.

### Modified Capabilities

## Impact

The Karta workspace shell, Settings, and skill library change. Existing storage and daemon contracts continue to serve these views.
