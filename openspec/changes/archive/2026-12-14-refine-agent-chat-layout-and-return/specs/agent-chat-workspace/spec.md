---
id: openspec.changes.archive.2026-12-14-refine-agent-chat-layout-and-return.specs.agent-chat-workspace.spec
title: Agent chat workspace — spec
type: change
area: openspec
status: archived
summary: Give dedicated agent chats a stable home for context and configuration while keeping the transcript and composer clear.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-19
---
# Spec Delta

## Purpose

Give dedicated agent chats a stable home for context and configuration while keeping the transcript and composer clear.

## ADDED Requirements

### Requirement: Quiet agent-chat status bar

Dedicated agent chats SHALL place the recorded handle and available workspace context in a status bar beneath the composer. Configure SHALL be available when the recorded agent can be edited.

#### Scenario: Presenting metadata

- **WHEN** an editable agent chat opens
- **THEN** the bar shows its handle, available ward context, and Configure outside the transcript
- **AND** optional model or memory details appear only with a known value and a clear meaning
- **AND** the bar remains usable at narrow widths and large text sizes without obstructing transcript or composer controls

#### Scenario: Missing or retired agent

- **WHEN** the recorded agent is unavailable or retired
- **THEN** the conversation remains readable with its known handle
- **AND** stale metadata and Configure are unavailable

### Requirement: A centered, quiet agent-chat start

Dedicated agent chats SHALL omit the Run details chip and popover. The welcome prompt SHALL center in the usable transcript area only in the loaded, writable, empty state.

#### Scenario: Starting and using an agent chat

- **WHEN** an empty agent chat is ready for a message
- **THEN** it shows the centered welcome prompt and no Run details control
- **AND** the prompt is absent during loading, read-only states, an in-flight first submission, or an active run
- **AND** historical chat content, run alerts, and Work history remain available

#### Scenario: Using an unassigned research chat

- **WHEN** the conversation has no recorded agent assignment and is an unassigned research session
- **THEN** its existing Run details behavior remains available

### Requirement: Return to the originating chat

When opened from a chat, the editor SHALL retain the originating session identity and return to it on Back, Cancel, or a successful save. A directory-origin edit SHALL retain its existing return behavior.

#### Scenario: Multiple chats and retained context

- **WHEN** the user configures an agent from one of its chats and returns
- **THEN** Karta opens that exact session with its unsent draft and per-chat model override
- **AND** keyboard focus returns to a meaningful control, and the transcript restores the reader's position when available
- **AND** an existing active run continues under its admitted configuration

#### Scenario: Navigation and recovery

- **WHEN** the user reloads the editor, navigates Back or Forward, or a save fails
- **THEN** a valid origin remains recoverable
- **AND** a failed save preserves the form and displays the error
- **AND** explicit Back or Cancel confirms discard when there are unsaved edits
- **AND** if the session or agent was removed, Karta presents a safe fallback without creating a replacement chat
