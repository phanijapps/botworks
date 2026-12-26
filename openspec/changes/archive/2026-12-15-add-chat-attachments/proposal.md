---
id: openspec.changes.archive.2026-12-15-add-chat-attachments.proposal
title: Add chat attachments — proposal
type: change
area: openspec
status: archived
summary: People need to send files with a question in Quick Chat and agent chats.
tags: [openspec, chat, session, svelte]
updated: 2026-12-19
---
# Proposal

## Why

People need to send files with a question in Quick Chat and agent chats. The agent needs a reference it can use to open each file, and the transcript needs to show which files went with each message.

## What Changes

- Add a file picker to the composer and accept files dropped anywhere in the chat message area on desktop and web.
- Show selected filenames in removable pills above the draft. Send the files with the message, including when the message consists only of attachments.
- Give the agent a scoped reference for each file and show filename pills below the saved user message. Keep those pills with the message across reloads and session switches.
- Make the maximum size per file and total per message configurable in the daemon. Show the effective limits in the composer.
- Surface upload errors in the composer and keep the draft available for retry until the message is accepted.

## Capabilities

### New Capabilities

- `chat-attachments` — compose, send, access, and display files attached to a chat message.

### Modified Capabilities

## Impact

The change spans the Svelte composer and transcript, daemon configuration and API, conversation storage, and the runtime paths for Quick Chat, agent chats, and messages steered into an active run.
