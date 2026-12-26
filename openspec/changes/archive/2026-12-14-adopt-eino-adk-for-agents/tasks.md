---
id: openspec.changes.archive.2026-12-14-adopt-eino-adk-for-agents.tasks
title: Adopt eino adk for agents — tasks
type: change
area: openspec
status: archived
summary: - [ ] 1.1 Exercise the pinned ADK with scripted models and capture the current expected behavior for root and child runs, model binding, one wire schema, tool execution order, chunk streaming, and…
tags: [openspec, wards, skills, hooks]
updated: 2026-12-19
---
# Tasks

## 1. Establish runtime parity

- [ ] 1.1 Exercise the pinned ADK with scripted models and capture the current expected behavior for root and child runs, model binding, one wire schema, tool execution order, chunk streaming, and cancellation.
- [ ] 1.2 Map model rounds, provider requests, steering, compaction, usage, durable writes, hook decisions, and terminal outcomes to explicit adapter boundaries before switching execution.

## 2. Move execution into Eino ADK

- [ ] 2.1 Wire the root and child model/tool loops through a shared ADK adapter within `engines/einohand`. Preserve the current session preparation, model policy, `bash` dispatch, persistence, and eventbus boundaries.
- [ ] 2.2 Keep companion eligibility, isolation, cancellation, and descendant event attribution in the current supervisor. Exercise timeout, failure, shutdown, late events, and cancellation with an outstanding child or shell call.

## 3. Load skills on demand

- [ ] 3.1 Implement `karta skill load <name>` through the existing capability inventory and update runtime help. Use the current personal and ward registry with an exact-name lookup, bounded loading, and typed refusals.
- [ ] 3.2 Exercise skill discovery and loading with scripted root and child models, including collisions, disabled and person-only skills, deleted or invalid files, and ward scope. Verify policy hooks and durable tool records.

## 4. Verify and cut over

- [ ] 4.1 Run `task test:engines`, `task test:daemon`, `task test:conformance:product`, and `task gates`. Verify Quick Chat, ward chats, scheduled runs, legacy transcripts, tool history, and the stop lifecycle against the applicable fixtures. Verify the previous binary reads the new conversation rows.
- [ ] 4.2 Remove the superseded loop, update the engine and affected repository instructions, and rerun relevant checks. Obtain read-only `zbot-reviewer` review and a green `task verify` after final edits.
