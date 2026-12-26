---
id: openspec.changes.archive.2026-12-13-agent-creation-wizard.design
title: Agent creation wizard — design
type: change
area: openspec
status: archived
summary: The first step names a new ward and chooses either the default location or a custom folder path.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-14
---
# Design

The first step names a new ward and chooses either the default location or a custom folder path. The wizard creates the ward and makes the new agent its default. The second step captures a display name, goal, notes, procedures, workflow, error handling, and Alaya preference. Advanced controls remain available. The YAML and prompt previews show the two files Karta will save.

The sparkle icon next to Goal sends the goal and notes to the same default model Quick Chat uses to draft the instruction sections. A ward registered during an interrupted save supplies its model policy on retry. Returned sections are editable and manual entry remains available when drafting is unavailable. Navigating between steps preserves the draft. The final confirmation first registers the ward, then saves the agent. A retry can reuse a ward registered during an earlier save attempt.
