---
id: openspec.changes.archive.2026-12-15-add-generative-agent-surfaces.tasks
title: Add generative agent surfaces — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Use matched synthetic fixtures for Deep Research, finance, sports, and a WhatsApp workflow to compare OpenUI Lang and A2UI JSON.
tags: [openspec, memory, recall, connector]
updated: 2026-12-19
---
# Tasks

## 1. Validate the shared catalog

- [x] 1.1 Use matched synthetic fixtures for Deep Research, finance, sports, and a WhatsApp workflow to compare OpenUI Lang and A2UI JSON. Record parse success, prompt and completion tokens, model requests, and latency. Verify the selected A2UI v1.0 schema revision and catalog against an upstream fixture.
- [x] 1.2 Prototype the four result layouts with the same Svelte component registry. Check keyboard navigation, narrow-window tables, theme tokens, timestamp and unit labels, and text-only fallback in Chromium and WebKitGTK.

## 2. Add the contract and publication path

- [x] 2.1 Define the bounded catalog and typed snapshot, agent setting, chat response field, and publication event in `contracts/openapi.yaml`. Run `task codegen` before changing handlers or client callers.
- [x] 2.2 Bind the opt-in capability and prompt at the root, check scope and catalog constraints, and stage one snapshot per run attempt through direct mediated dispatch. Refuse script bridge publication, keep the Bash schema count unchanged, and verify bounded publish call history in live, replayed, and compacted model input.
- [x] 2.3 Commit the final answer, card, successful attempt outcome, and durable publication event in one transaction. Broadcast the event after commit, keep attempt ownership through finalization, and tie review attribution to recorded same-attempt work.

## 3. Render and verify

- [x] 3.1 Add the Svelte transcript adapter and host-owned viewing controls. Keep ordinary chat and unsupported payloads on the existing written-answer path.
- [x] 3.2 Verify hostile input, forged review references, interruption after staging, crash before commit and after commit before broadcast, failed later attempts on a reused execution ID, disconnected streams, and old transcripts. Verify that the renderer never sends an agent action or fetches a model-supplied asset.
- [x] 3.3 Run contract and backend verification, product conformance, frontend and desktop checks, and read-only repository review. Make opt-in available to ward agents after all four fixtures pass. Exercise the WhatsApp draft preview and text fallback locally with no messaging connector.

## 4. Stop repeat publication

- [x] 4.1 Finalize the first accepted card with one tool-free answer call. Cover refusals, duplicate publication, cancellation, and replay.

## 5. Visual blocks

- [x] 5.1 Ship charts, ward images with annotations, and stickers through validation, publication, and replay. Verify local asset ownership and text fallback.

## 6. Research image guidance and recall visibility

- [x] 6.1 Give eligible research runs a working multi-image publication example and require a verified match to each pictured option.
- [x] 6.2 Record automatic Alaya context outcomes as counts or status on the run timeline without persisting query or recalled text.

## 7. Quick Chat visual cards and carousels

- [x] 7.1 Stage and finalise cards in Quick Chat, using bounded local attachments, atomic reply persistence, and written fallback.
- [x] 7.2 Group consecutive image blocks in a manual, keyboard-accessible carousel shared by Quick Chat and agent chats. Verify save, replay, and existing single images.
