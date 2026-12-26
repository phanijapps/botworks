---
id: openspec.changes.archive.2026-12-15-manage-agent-component-catalog.tasks
title: Manage agent component catalog — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Check the library and editor with finance, sports, research, and WhatsApp examples in the current Settings shell.
tags: [openspec, chat, contract, svelte]
updated: 2026-12-19
---
# Tasks

## 1. Confirm the authoring design

- [x] 1.1 Check the library and editor with finance, sports, research, and WhatsApp examples in the current Settings shell. Verify keyboard reordering, preview parity, empty state, and recovery from invalid data and stale publishes.

## 2. Add a local catalog lifecycle

- [x] 2.1 After the base Generative UI change, define draft, preview, publish, retire, and list operations in `contracts/openapi.yaml` and regenerate clients before implementing handlers.
- [x] 2.2 Store drafts and immutable revisions under the daemon’s configuration root. Validate installed blocks and typed inputs, publish atomically with expected revisions, and cover interrupted writes and invalid persisted data.
- [x] 2.3 Resolve and pin the offered layouts during run preparation. Bind selected-agent grants to durable registration identities and verify that deletion and same-name recreation do not inherit access. Enforce catalog limits before expanding eligible results into the existing A2UI snapshot. Keep prior history readable after revision and retirement.

## 3. Wire Settings and verify

- [x] 3.1 Implement the Settings library, editor, and local preview using existing Svelte components and the chat renderer. Add built-in examples and verify no model request is made by preview.
- [x] 3.2 Run contract, backend, frontend, and Wails verification. Exercise cross-agent scope, concurrent publish, revision replay, and recovery on restart. Obtain read-only review.

## 4. Visual layouts

- [x] 4.1 Let operators add and preview chart, image, and sticker blocks. Verify reuse in chat.
- [x] 4.2 Make installed component types visible on the Components landing page and let each type start a draft.
