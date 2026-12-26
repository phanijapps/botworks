---
id: openspec.changes.archive.2026-12-13-ward-runtime-files.design
title: Ward runtime files — design
type: change
area: openspec
status: archived
summary: A ward keeps its shared rules in .zbot/SYSTEMINSTRUCTIONS.md.
tags: [openspec, memory, distiller, recall]
updated: 2026-12-14
---
# Design

A ward keeps its shared rules in `.zbot/SYSTEM_INSTRUCTIONS.md`. The rules apply to the ward's agent and its delegated companions. Agent-specific instructions define the role within those rules. The wizard saves the approved instructions at ward scope and creates `.zbot/skills/` for ward skills.

Existing inline agent instructions remain readable. If exactly one active agent owns a ward and uses a legacy prompt file, Karta moves that file to the ward's new instructions path when the target is free. Wards with multiple active agents or an existing ward instructions file keep their separate legacy prompts. A retired agent's file is never promoted.

Skill discovery includes both `.zbot/skills/<skill>/SKILL.md` and the older `.agents/skills/` location. The new location wins a duplicate ward skill. Local-only ward skills are excluded from background model indexing.

The engine loads `.zbot/MEMORY.md` as shared guidance on each ward run. The Alaya setting controls shared memory and knowledge tools, automatic recall, and distillation. A transcript that contains work performed with Alaya disabled stays out of distillation until it is cleared.

After SQLite records a completed, failed, or cancelled execution, Karta updates `.zbot/history.jsonl` with one record per local calendar date. Each record summarizes the outcomes and includes the session IDs, titles, and latest outcome for the date. History stays in the folder through moves and needs no model call.
