---
id: openspec.changes.archive.2026-12-15-add-chat-attachments.tasks
title: Add chat attachments — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Define effective-limit discovery, upload, download, attachment metadata, and submit identifiers in contracts/openapi.yaml, then regenerate Go and TypeScript clients with task codegen.
tags: [openspec, chat, session, compaction]
updated: 2026-12-19
---
# Tasks

## 1. Contract and storage

- [x] 1.1 Define effective-limit discovery, upload, download, attachment metadata, and submit identifiers in `contracts/openapi.yaml`, then regenerate Go and TypeScript clients with `task codegen`.
- [x] 1.2 Add daemon configuration and strict validation for per-file and combined size limits. Cover defaults, custom values, exact boundaries, invalid configurations, and stale client limits after a restart.
- [x] 1.3 Commit accepted user rows and attachment ownership atomically. Return filename metadata on message history, replay, and the existing send responses.
- [x] 1.4 Add counted-byte staging, bounded resource use, expiry, and partial-upload cleanup. Verify clear and delete invalidate in-flight uploads and stale references.

## 2. Runtime and send behavior

- [x] 2.1 Route attachment references through streaming Quick Chat and agent sends. Include a file manifest in model context and resolve reads through the conversation-scoped Karta bridge, including earlier files after compaction.
- [x] 2.2 Carry references through steering receipts and confirmed-undelivered follow-up recovery. Verify duplicate submissions, submission identifiers reused with a changed payload, unknown delivery, and lower limits after a submission was accepted.
- [x] 2.3 Verify with a scripted loopback model that an agent can read both of two identically named files by reference. Cover missing, expired, and cross-session references, plus upload failures and cancellation after acceptance.

## 3. Composer and transcript

- [x] 3.1 Add the paperclip picker, chat-area file drop target, removable draft pills, and per-file feedback using daemon-provided limits. Verify fresh conversations, attachment-only sends, and an upload batch with a failed file.
- [x] 3.2 Render persistent filename pills directly below the owning user message. Wire the pills to scoped downloads and verify wrapping and keyboard access at narrow widths.
- [x] 3.3 Exercise file pick and native drop in the browser and in Wails WebKit. Verify expired uploads, cancellation, session switching during upload, draft recovery after reload, reconnect, and transcript pagination. Run the frontend, backend, contract, and desktop checks.
