---
id: openspec.changes.archive.2026-12-14-adopt-eino-adk-for-agents.proposal
title: Adopt eino adk for agents — proposal
type: change
area: openspec
status: archived
summary: Karta already discovers skills and delegates tasks to companion agents.
tags: [openspec, wards, skills, hooks]
updated: 2026-12-19
---
# Proposal

## Why

Karta already discovers skills and delegates tasks to companion agents. Both paths rely on the engine’s custom model/tool loop, and skill discovery currently returns metadata and paths. Use CloudWeGo Eino ADK for the model/tool loop and give agents an explicit way to load an eligible skill by name.

## What Changes

- Run ward agents and delegated companions through Eino ADK inside the existing engine. Use the current daemon contract and stored conversation history.
- Add on-demand skill loading through `karta skill load <name>`. Reuse the current personal and ward skill inventory, visibility rules, and name precedence.
- Keep companions callable by eligible parent agents during a run. Each companion gets its own execution context and returns a result to its parent. The existing delegation verbs and session hierarchy continue to apply.
- Carry forward Karta’s model routing, permissions, hooks, budgets, cancellation, and Timeline Tree. Verify these behaviors before removing the custom loop.

## Capabilities

### New Capabilities

- `agent-execution` — Session and delegated execution, on-demand skill loading, and durable run lifecycle.

### Modified Capabilities

## Impact

The execution changes live in `engines/einohand`. The existing agent YAML, skill directories, HTTP/SSE contract, desktop UI, and SQLite data need no migration. The first release targets the pinned Eino dependency and retains one model-facing tool, `bash`.
