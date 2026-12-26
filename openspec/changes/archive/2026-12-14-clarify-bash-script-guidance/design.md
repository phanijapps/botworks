---
id: openspec.changes.archive.2026-12-14-clarify-bash-script-guidance.design
title: Clarify bash script guidance — design
type: change
area: openspec
status: archived
summary: The engine accepts multiline Bash and already exposes scoped Karta capabilities to scripts through the run bridge.
tags: [openspec, skills, frontend]
updated: 2026-12-19
---
## Context

The engine accepts multiline Bash and already exposes scoped Karta capabilities to scripts through the run bridge.

## Goals / Non-Goals

Help the model combine related work while preserving review points that depend on model judgment. Keep the existing tool and skill discovery paths.

## Decisions

Lead with the type of work to group. Describe the `command` argument as a command or multiline script and make the distinction between a direct Karta command and a shell script explicit. Keep compact output guidance and explicitly support reading a matching skill in full.

## Risks / Trade-offs

Fewer Bash calls need not mean fewer model requests. Compare both measures alongside task success and treat a small scripted comparison as directional evidence.

## Migration Plan

Ship the updated descriptions with the next build. The change needs no migration.
