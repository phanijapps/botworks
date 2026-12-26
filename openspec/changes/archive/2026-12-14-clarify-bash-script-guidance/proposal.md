---
id: openspec.changes.archive.2026-12-14-clarify-bash-script-guidance.proposal
title: Clarify bash script guidance — proposal
type: change
area: openspec
status: archived
summary: The Bash tool accepts entire scripts, but its current guidance emphasizes individual commands.
tags: [openspec, skills, contract, frontend]
updated: 2026-12-19
---
## Why

The Bash tool accepts entire scripts, but its current guidance emphasizes individual commands. Its output guidance also discourages whole-file reads, including the skill files the catalog asks models to read before using a skill.

## What Changes

- Explain when to combine related operations into one script and when to inspect output in a separate call.
- Describe how scripts can call Karta capabilities and surface a compact result.
- Tell models to read a matching SKILL.md in full before following its procedure.

## Capabilities

### New Capabilities

- `bash-tool-guidance` — Model-facing guidance for scripts and skill reads.

### Modified Capabilities

## Impact

Updates the descriptions sent with the existing Bash tool. Argument names, validation, dispatch, and API contracts retain their current behavior.
