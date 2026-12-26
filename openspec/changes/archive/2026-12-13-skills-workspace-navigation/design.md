---
id: openspec.changes.archive.2026-12-13-skills-workspace-navigation.design
title: Skills workspace navigation — design
type: change
area: openspec
status: archived
summary: Agents already owns its directory and creation workflow.
tags: [openspec, skills, frontend, agent]
updated: 2026-12-14
---
## Context

Agents already owns its directory and creation workflow. Settings has a shortcut to it and currently hosts the full Skills management screen.

## Goals / Non-Goals

Skills belongs between Agents and Schedules. Its two jobs are previewing installed skill instructions and safely importing local packages. The daemon API and agent workflows are outside this UI change.

## Decisions

Use the existing workspace routing and sidebar row, including compact and drawer modes. Share the Agents directory layout, list styling, and token-driven controls. Show a skill's description and source in a read-only detail view. Move the archive preview into the shared modal style. Keep archive preview, warnings, conflict handling, and confirmation on the existing API. Remove marketplace browsing and edit and delete controls from the view.
