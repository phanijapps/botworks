---
id: openspec.changes.archive.2026-12-13-separate-ward-and-companion-agents.tasks
title: Separate ward and companion agents — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Update contracts/openapi.yaml for agent types, default selection, and invalid launch responses.
tags: [openspec, wards, chat, session]
updated: 2026-12-14
---
# Tasks

## 1. Define agent roles and ward assignments

- [x] 1.1 Update `contracts/openapi.yaml` for agent types, default selection, and invalid launch responses. Run `task codegen` before editing handlers and verify the generated Go and TypeScript clients show the same fields and responses.
- [x] 1.2 Update agent YAML loading, API mutations, and registry validation. Resolve missing types to companion, require a ward for ward agents, and validate that each ward has at most one default. Document upgrade behavior and test untyped definitions, explicit types, and invalid external edits.

## 2. Enforce eligibility at execution boundaries

- [x] 2.1 Bind ward and agent when creating a named session. Use the configured default for ward launches and otherwise unassigned warden runs. Cover missing, stale, and wrong-ward assignments without partial session creation.
- [x] 2.2 Apply root eligibility to direct commands, continuation, and schedules. Verify historical companion transcripts and schedule histories remain readable while new root work requires an eligible agent.
- [x] 2.3 Apply companion eligibility both to the delegation roster and to named child admission. Update the runtime documentation, and verify the same companion can serve two wards and that the parent session receives the result and lifecycle events.

## 3. Update Karta's shared UI

- [x] 3.1 Filter the main Agents directory and relevant launch surfaces to eligible ward agents. Update the product context and UI documentation. Cover the empty directory, creation with a ward, New chat, Quick Chat, and agent-group disclosure in browser tests.
- [x] 3.2 Put historical companion conversations under Other chats, explain the launch restriction there, and surface incompatible schedules with a reassignment action. Verify the transcript and delegated results still open, and the schedule can be reassigned.

## 4. Verify the complete flow

- [x] 4.1 Run affected backend, API conformance, and frontend checks. Verify a fresh and an upgraded home in browser and Wails, including empty Agents, ward-agent creation, one-click launch, history browsing, and cross-ward companion reuse. Complete repository review and `task verify`.
