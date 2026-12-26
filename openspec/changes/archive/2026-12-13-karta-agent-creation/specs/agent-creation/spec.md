---
id: openspec.changes.archive.2026-12-13-karta-agent-creation.specs.agent-creation.spec
title: Agent creation — spec
type: change
area: openspec
status: archived
summary: Give people a consistent way to create and manage agents and to return to the conversations they started with each agent.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-14
---
# Agent Creation and Chats

## Purpose

Give people a consistent way to create and manage agents and to return to the conversations they started with each agent.

## ADDED Requirements

### Requirement: Main sidebar destinations

Karta SHALL show Chats, Agents, Schedules and Memory in the main sidebar, with Settings at the bottom. The conversation sidebar SHALL appear only in Chats.

#### Scenario: Open Schedules or Memory

- **WHEN** the user selects Schedules or Memory
- **THEN** Karta SHALL open that existing view in the main pane and hide the conversation sidebar

### Requirement: Chats navigation

Karta SHALL show a secondary sidebar when Chats is selected. It SHALL contain New chat, Quick Chat, and expandable agent groups with their conversations nested beneath them.

#### Scenario: Navigate and create conversations

- **WHEN** the user opens Chats or its compact navigation
- **THEN** Karta SHALL omit the Wards destination, ward groups and the New Research action
- **AND** New chat SHALL be the action to start a new conversation
- **AND** existing conversations SHALL remain reachable by agent or under Other chats regardless of their stored workspace binding

#### Scenario: Open or edit a previously configured agent

- **WHEN** the user opens an agent or conversation with an existing ward binding
- **THEN** Karta SHALL omit ward controls and preserve the binding on unrelated edits

#### Scenario: Use Quick Chat

- **WHEN** the user picks Quick Chat in the Chats sidebar
- **THEN** Karta SHALL open the existing Quick Chat with model selection and message sending available

#### Scenario: Start and reopen an agent chat

- **WHEN** the user starts a chat with an agent and later reopens Karta
- **THEN** the chat SHALL appear under that agent
- **AND** selecting it SHALL reopen the same conversation with that agent selected

#### Scenario: Read replies in a named agent chat

- **WHEN** the named agent replies across successive conversation turns
- **THEN** Karta SHALL show each reply inline with the agent's identifying mark
- **AND** reports from delegated child executions SHALL remain in the run details

#### Scenario: Open an existing conversation without an agent

- **WHEN** an existing conversation has no stored agent assignment
- **THEN** Karta SHALL make the conversation available in Chats without assigning it to an agent

#### Scenario: Reopen a chat whose agent is unavailable

- **WHEN** the stored agent is unavailable
- **THEN** the conversation SHALL remain visible and readable
- **AND** Karta SHALL prevent sending until the agent is available

### Requirement: Agents roster

Karta SHALL provide a full-width roster in Agents, with a two-column grid at desktop widths, an action to create an agent, and rows that open agent details.

#### Scenario: Open an agent

- **WHEN** the user opens an agent from the roster
- **THEN** Karta SHALL show that agent's details with Chat and Configure available

### Requirement: Create an agent

Karta SHALL open New agent over the Agents roster and focus Name. The dialog SHALL show Name, optional Display name, optional Description, optional System prompt, and an Advanced disclosure. Karta SHALL show the draft identity for Chats and a read-only YAML preview of the validated creation values.

#### Scenario: Preview the agent in Chats

- **WHEN** the user enters a valid name or changes the optional display name
- **THEN** the preview SHALL update the agent mark, display label and chat handle with the draft values
- **AND** changing only Display name SHALL leave the chat handle derived from Name

#### Scenario: Open the creation dialog in the desktop app

- **WHEN** the user selects Create agent in the desktop window
- **THEN** both the Name field and the Create agent action SHALL be visible and accept pointer input
- **AND** focus SHALL land on Name

#### Scenario: Create an agent

- **WHEN** the user submits a valid unused name
- **THEN** Karta SHALL save the agent through the existing agent creation API, close the dialog and show the new agent in the roster

#### Scenario: Review the YAML before saving

- **WHEN** the user edits a valid field or a supported setting under Advanced
- **THEN** the preview SHALL show the corresponding value using the daemon’s YAML key
- **AND** the proposed filename SHALL use Name
- **AND** collapsing Advanced SHALL retain its values in the preview and submission

#### Scenario: Preserve tool and MCP list semantics

- **WHEN** a list of tools or MCP servers is explicitly disabled
- **THEN** the preview and submission SHALL represent that choice as an empty list
- **AND** a list left unrestricted SHALL omit the key

#### Scenario: Handle a validation or save error

- **WHEN** submission fails
- **THEN** the dialog SHALL show the error and keep the draft available for correction

#### Scenario: Cancel an unsaved draft

- **WHEN** the user cancels or presses Escape before submission
- **THEN** the dialog SHALL close without creating an agent and restore focus to Create agent

### Requirement: Extend the workspace with registry-defined themes

The refreshed screens SHALL use shared color roles from Karta’s theme registry. Each registered theme SHALL provide Light and Dark palettes and appear automatically in Appearance. System mode SHALL use the operating system’s current light or dark preference.

#### Scenario: Register a palette

- **WHEN** a future theme is added to the shared registry
- **THEN** the Appearance gallery, primary navigation, Chats, Agents and the New agent dialog SHALL render it from that entry
- **AND** its text, controls, focus, errors and YAML syntax SHALL meet the shared theme contrast checks in both modes

#### Scenario: Preserve a theme from a newer client

- **WHEN** a client reads a saved theme slug it does not recognize
- **THEN** it SHALL render Graphite in the selected mode
- **AND** saving a layout or mode change SHALL preserve the original theme slug
- **AND** the saved slug SHALL change only when the user chooses a theme or resets appearance

### Requirement: Verify the workspace layout against the mockups

Karta SHALL keep the primary navigation distinct from the conversation sidebar and use the same visual hierarchy across the accepted Chats, Agents and New agent screens. The app SHALL keep the controls and active selection accessible at narrower widths.

#### Scenario: Review the running desktop

- **WHEN** the approved views are opened in the running app with representative data and the selected palette
- **THEN** the visible navigation, roster and dialog SHALL follow the layout in the design references
- **AND** a narrow layout SHALL retain access to the same destinations and actions
