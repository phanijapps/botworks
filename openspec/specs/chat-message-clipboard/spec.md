---
id: openspec.specs.chat-message-clipboard.spec
title: chat-message-clipboard Specification
type: spec
area: openspec
status: active
summary: Let people copy individual prompts and answers from the transcript in Quick Chat and agent sessions, preserving message text and Markdown.
tags: [openspec, prompts, chat, session]
updated: 2026-12-19
---
# chat-message-clipboard Specification

## Purpose
Let people copy individual prompts and answers from the transcript in Quick Chat and agent sessions, preserving message text and Markdown.

## Requirements

### Requirement: Copy an individual message

The transcript SHALL provide a keyboard and pointer accessible copy control on each saved user message and each saved assistant reply with text. The action SHALL copy the selected message's text, preserving line breaks and Markdown syntax. It SHALL report the result of the clipboard write and leave the conversation in place.

#### Scenario: Copy a prompt or reply

- **WHEN** a person activates a copy control in Quick Chat or an agent session
- **THEN** the clipboard contains that message's text, including any Markdown links and fenced code, and the control confirms the copy

#### Scenario: A message is in flight

- **WHEN** a prompt is being sent or a reply is streaming
- **THEN** the copy control becomes available when the saved message appears in the transcript

#### Scenario: The clipboard write fails

- **WHEN** the browser or desktop webview cannot write to the clipboard
- **THEN** the control reports the failure and remains available to retry
