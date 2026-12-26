---
id: openspec.changes.archive.2026-12-15-add-chat-attachments.design
title: Add chat attachments — design
type: change
area: openspec
status: archived
summary: Chat.svelte sends Quick Chat over SSE and routes agent chat through the research send path.
tags: [openspec, memory, wards, chat]
updated: 2026-12-19
---
# Design

## Context

`Chat.svelte` sends Quick Chat over SSE and routes agent chat through the research send path. The active-run path uses `steerSession`. `ChatSend`, `UserInput`, and `ChatMessage` currently carry text without inbound file references. Generated result cards already demonstrate durable assets associated with a transcript row, with their own ward image source rules.

## Goals

Use one attachment model across both shells and all three send paths. Preserve the existing local-first conversation and ward boundaries, the one Bash tool, and compatibility with text-only clients.

## Decisions

- **Limits.** Add `attachments.max_file_mib` and `attachments.max_message_mib` to `~/.zbot/config.yaml`. Default to 20 MiB per file and 40 MiB combined, with eight files per message. Read the settings at daemon startup. Validate positive integer values, safe conversion to bytes, and a message limit at least as large as the file limit. Publish effective limits through a read-only API. Both clients show and use those values for preflight. The daemon counts actual bytes during upload and rechecks the complete selection at send time. Refresh preflight after a limit rejection. Apply changes to subsequent sends and steering admissions. Previously accepted messages and queued submissions retain their file access.
- **Composer.** Keep separate drafts by conversation. The paperclip opens a multiple-file picker, and drag feedback appears only for a file drag over chat. Use the existing pill and focus tokens. Capture the originating session and selected files together before staging. Show per-file progress and failure. Hold the whole message if any included file fails. Keep successful staged files for retry or let the user remove a file explicitly. Active uploads survive navigation within the app and stay associated with the originating conversation. If reload interrupts an unaccepted upload, preserve recoverable text and report any local files that must be selected again.
- **Contract and storage.** Stage files under opaque conversation-scoped IDs and add optional references to `ChatSend` and steering `UserInput`. Return metadata on `ChatMessage` in history and terminal exchange responses. Support attachment-only sends by validating the presence of text or files. Allow staging for the existing lazy `default` Quick Chat before its first user row, and use the existing session creation flow for new agent chats. Store bounded file data and ownership in the local conversation database with bounded memory reads and writes. Link references to the accepted message atomically, and gate staging and commit on the same session generation used for clear and delete. Bound pending bytes and concurrent transfers and expire unclaimed staging data. Keep file bytes out of history and SSE responses. Serve pills through an owner-checked attachment download with a safe filename.
- **Runtime.** Render the preserved user text alongside a short attachment manifest when preparing model context. Resolve opaque references through the run-bound Karta bridge under the current conversation using the existing Bash capability. Materialize disposable copies with generated filenames when tools need a local path. Apply the runtime's existing home, session, and local-only policy. Allow the root run to list filename metadata and resolve previous attachments in the same conversation after context compaction. Report a failed read explicitly so the agent can explain which file it could not inspect.
- **Active runs and retries.** Bind file reservations to existing steering receipts and adopt them atomically when the real row is injected. Reuse the undelivered steering recovery UI to restore text and files together. Treat delivery that cannot be confirmed as ambiguous and reconcile it before enabling resend. Use one session-scoped submission identifier for retries across normal and steering routes. A repeated identifier with the same text and files returns the recorded result. A different payload under that identifier is a conflict. Keep an accepted submission's original authorization even if its files exceed a later size limit.

## Risks and trade-offs

- **Interrupted uploads and duplicate sends.** Reuse valid staged files and refresh expired reservations when the local source still exists. Clean up partial bytes after cancellation, interrupted transfer, or a storage error. Reconcile the submission identifier before sending again.
- **User-controlled names and contents.** Use generated IDs for storage and tool resolution, render names as text, and serve downloads as attachments. Keep file inspection explicit through the existing runtime controls.
- **Transcript growth.** Return metadata only, retain bounded bytes locally, and expire abandoned uploads. Remove committed files with their conversation.
- **Desktop and browser drag behavior.** The Linux GTK3 shell checks that the pointer landed in the chat area before opening a native file. It stages the file through the generated daemon client and delivers only scoped references to the draft. The browser stages selected files on Send. Both paths submit the same message references. The file picker is available across desktop builds and in the browser.

## Migration plan

Add storage and API fields without backfilling existing messages. Older config files use the defaults. Follow the existing strict configuration policy and identify an invalid limit by key at startup. Regenerate clients from the contract, verify compatibility with text-only sends and saved transcripts, then ship the updated daemon and UI together.
