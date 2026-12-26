---
id: openspec.changes.refine-agent-workspace.specs.conversation-workspace.spec
title: Conversation workspace requirements
type: change
area: openspec
status: active
summary: Keep task entry and reading comfortable as conversation state and window size change.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Spec Delta

## Purpose

Keep task entry and reading comfortable as conversation state and window size change.

## ADDED Requirements

### Requirement: Preserve navigation and improve reading comfort

The workspace SHALL preserve the navigation rail, Chats sidebar, header, resize handles and saved layouts while keeping conversation text readable at every supported width.

#### Scenario: Desktop with both panels open
- **WHEN** a user opens a conversation with a long heading at 1280 × 720 and docks a 318 px inspector
- **THEN** the heading can be read in full on demand, the transcript reflows and the composer remains reachable without horizontal page scroll

#### Scenario: Narrow screen with draft
- **WHEN** a user switches between Chats, the conversation and Outputs at 390 × 844
- **THEN** each surface occupies one column and returning restores draft, model and scroll position

#### Scenario: Change appearance
- **WHEN** the user switches theme while a reply streams
- **THEN** selection and keyboard focus remain discernible, the reply continues once and the layout does not shift

### Requirement: Offer editable starting points

Quick Chat SHALL retain three editable starters. Empty agent chats SHALL show only relevant supported examples and keep free text available.

#### Scenario: Choose an example
- **WHEN** the user selects Plan a task, Compare options or Summarize a document in an empty draft
- **THEN** the editable request receives focus without sending, uploading a file or changing the model

#### Scenario: Preserve work
- **WHEN** a nonempty draft is restored or the transcript receives its first message
- **THEN** starter controls disappear without overwriting text or attachments

#### Scenario: Unknown capabilities
- **WHEN** an agent has no supported examples
- **THEN** the welcome still identifies the agent and offers free text without promising tools

### Requirement: Keep the composer usable across states

The bottom composer SHALL keep attachment, Agent, Skill, model, context and submission controls operable where supported, including on narrow screens.

#### Scenario: Multiline input
- **WHEN** text grows beyond the available space with attachments present
- **THEN** the input scrolls internally, submission stays reachable and choosing a model preserves draft and attachments

#### Scenario: Unavailable action
- **WHEN** the draft cannot be sent or a submission is pending
- **THEN** the submit action is disabled with an accessible reason and repeated activation creates no duplicate request

#### Scenario: Motion preference
- **WHEN** a run starts with reduced motion or the user pauses composer animation
- **THEN** the static outline and textual status remain visible and the run continues
