---
id: openspec.changes.archive.2026-12-13-ward-runtime-files.specs.ward-runtime-files.spec
title: Ward runtime files — spec
type: change
area: openspec
status: archived
summary: Portable ward guidance and agent instructions, scoped Alaya access and local daily history.
tags: [openspec, memory, recall, wards]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Portable ward guidance and agent instructions, scoped Alaya access and local daily history.

## ADDED Requirements

### Requirement: Use durable ward and agent files

Karta SHALL use ward-owned system instructions, ward skills, shared guidance and local daily history while preserving existing agent instructions.

#### Scenario: Run an agent with ward files

- **WHEN** a new ward agent starts a run
- **THEN** Karta supplies .zbot/SYSTEM_INSTRUCTIONS.md as ward rules, makes .zbot/skills available, and loads .zbot/MEMORY.md as shared guidance
- **AND** the agent can run with Alaya recall and writes disabled while retaining MEMORY.md

#### Scenario: Delegate work within a ward

- **WHEN** a ward agent delegates a task to a companion
- **THEN** the companion receives the ward's rules alongside its own role and task

#### Scenario: Preserve earlier agent instructions

- **WHEN** a single active ward agent uses a legacy prompt and the ward has no shared rules file
- **THEN** Karta can move that prompt to .zbot/SYSTEM_INSTRUCTIONS.md
- **AND** separate prompts in a multi-agent ward remain per-agent

#### Scenario: Maintain a daily history record

- **WHEN** work completes in a ward
- **THEN** Karta maintains one dated JSONL record for that ward and day using recorded work outcomes and session references
- **AND** daily summary updates require no model call
