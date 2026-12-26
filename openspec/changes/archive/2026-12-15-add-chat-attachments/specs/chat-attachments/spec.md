---
id: openspec.changes.archive.2026-12-15-add-chat-attachments.specs.chat-attachments.spec
title: Chat attachments — spec
type: change
area: openspec
status: archived
summary: People can send files as part of a chat message.
tags: [openspec, chat, desktop, frontend]
updated: 2026-12-19
---
# Chat attachments

## Purpose

People can send files as part of a chat message. The agent can open the exact files referenced by the message, and the transcript records their filenames.

## ADDED Requirements

### Requirement: Add files to a draft

Karta SHALL offer a keyboard-accessible file picker in the composer and accept file drops over the chat message area in desktop and web. The draft SHALL show removable filename pills, scoped to the current conversation. A draft with at least one valid attachment SHALL be eligible to send without text.

#### Scenario: Pick and drop several files

- **WHEN** the user picks a file and drops two more over the transcript
- **THEN** the composer shows all three filenames in selection order and the user can remove any one before sending

#### Scenario: Drop a folder or exceed the attachment limit

- **WHEN** a dropped item is a folder or the selection exceeds the configured file count or size limit
- **THEN** Karta identifies the rejected items and keeps the valid draft text and files

#### Scenario: Drop files into a fresh conversation

- **WHEN** the user attaches a file before sending the first message in Quick Chat or an agent chat
- **THEN** the file can be sent with the first user turn in that conversation

#### Scenario: A pending draft is open in another conversation

- **WHEN** the user switches conversations while an attachment is selected or uploading
- **THEN** the draft and upload stay assigned to their original conversation
- **AND** if a reload interrupts a transfer, the UI identifies any files the user must select again

### Requirement: Configurable attachment size limits

Karta SHALL let the operator configure the maximum size of a file and the combined attachment size of a message. The daemon SHALL publish the effective limits to both clients and enforce them against the actual uploaded bytes and the complete submission. Changes SHALL apply to new submissions while preserving accepted messages and admitted steering submissions.

#### Scenario: Defaults or custom limits are active

- **WHEN** the daemon starts with unset or valid custom limits
- **THEN** the web and desktop composers use the published limits of 20 MiB per file and 40 MiB combined by default, or the configured values
- **AND** files at exactly the applicable limit are allowed

#### Scenario: New limits reject a staged batch

- **WHEN** a file or staged batch would exceed the effective limit when it is sent
- **THEN** Karta reports the current limit and holds the whole draft for correction or retry

#### Scenario: Invalid size configuration

- **WHEN** a configured limit is zero, negative, out of range, or the combined limit is smaller than the file limit
- **THEN** the startup error identifies the invalid setting

### Requirement: Send usable attachment references

Karta SHALL accept an attachment-bearing message only when its referenced files are available to that conversation. The agent SHALL receive the filenames and references for the accepted user turn and be able to read the associated files through its existing runtime. Both ordinary sends and messages admitted into an active run SHALL carry their attachments.

#### Scenario: A message asks the agent to use two files

- **WHEN** the user sends a message with two files in Quick Chat or an agent chat
- **THEN** the agent receives two distinct references and can read the exact uploaded bytes for each file, even if the filenames match

#### Scenario: An upload fails before acceptance

- **WHEN** upload or validation fails before the user message is accepted
- **THEN** the composer keeps the text and all selected files, identifies the failed file, and waits for a retry or explicit removal before sending

#### Scenario: The response to an accepted send is lost

- **WHEN** the client retries the same submission after losing its response
- **THEN** Karta returns the existing outcome without creating another message or delivering the files again

#### Scenario: An unclaimed upload expires

- **WHEN** a draft is retried after its temporary upload reservation expired
- **THEN** Karta uploads the file again if the local source is available or asks the user to select it again

#### Scenario: A reply fails after acceptance

- **WHEN** the message is accepted and the subsequent reply fails or is cancelled
- **THEN** the accepted message and its attachment references are still available in the conversation

#### Scenario: An active run ends during an attachment-bearing send

- **WHEN** a message is submitted to the active run as it finishes
- **THEN** any accepted delivery contains the message and all attachments together and creates at most one user turn
- **AND** if the run closes before delivery, Karta makes the submission available as a follow-up with its files intact

#### Scenario: Steering delivery cannot yet be confirmed

- **WHEN** the client has a queued submission with an unknown delivery outcome
- **THEN** Karta distinguishes it from a confirmed undelivered submission and reconciles its outcome before offering resend

### Requirement: Show attachments with their owning message

Karta SHALL show one filename pill per accepted attachment directly below the user message text. The pills SHALL remain associated with that message after reconnect, reload, pagination, and session switching. An attachment-only message SHALL show its filename pills as its visible content.

#### Scenario: Reopen a conversation containing attachments

- **WHEN** a person reloads a conversation after sending a file
- **THEN** the filename appears once under the owning user message and is accessible by keyboard for download

### Requirement: Scope attachment access to the conversation

Karta SHALL store accepted attachments locally and resolve their references within the owning conversation. Clearing or deleting the owning conversation SHALL remove their availability. Attachment names SHALL be treated as display data.

#### Scenario: A reference belongs to another conversation

- **WHEN** a send, download, or runtime read attempts to use a reference from another conversation
- **THEN** Karta denies access without disclosing the file

#### Scenario: A filename contains path or markup characters

- **WHEN** the user sends a file with path-like or markup-like text in its name
- **THEN** Karta displays a safe filename and uses a generated reference to locate the bytes

#### Scenario: Clear or delete races with an upload

- **WHEN** a conversation is cleared or deleted while a file is uploading or staged for that conversation
- **THEN** the in-flight submission cannot attach to the cleared or deleted conversation and the staged bytes are reclaimed

#### Scenario: A later instruction refers to a saved file

- **WHEN** the agent needs to find a prior attachment in the same conversation after context compaction
- **THEN** it can find the filename and resolve the same file through the conversation's attachment references
