---
id: openspec.changes.archive.2026-12-16-add-agent-row-new-chat.specs.agent-chat-launch.spec
title: Agent chat launch — spec
type: change
area: openspec
status: archived
summary: Let users start a fresh chat directly from an agent in the Chats pane while preserving access to that agent's conversation history.
tags: [openspec, chat, session, frontend]
updated: 2026-12-19
---
# Agent chat launch

## Purpose

Let users start a fresh chat directly from an agent in the Chats pane while preserving access to that agent's conversation history.

## ADDED Requirements

### Requirement: Chat launch is available on eligible agent rows

The Chats pane SHALL provide a separate, trailing New chat button for every agent offered by the agent picker. It SHALL reveal the button on row hover and keyboard focus, and keep it visible where hover is unavailable. Revealing the button SHALL preserve row alignment.

#### Scenario: Hover and move to the action
- **WHEN** a user hovers over an eligible agent and moves onto its plus
- **THEN** the button stays visible and its name identifies the agent

#### Scenario: An agent row is hovered or selected
- **WHEN** an eligible agent row is hovered, focused, or selected
- **THEN** a single rounded row surface spans the history button and inset plus
- **AND** the agent name and avatar toggle history without a visible chevron
- **AND** the plus remains a separate action with its own focus indicator

#### Scenario: Navigate by keyboard or touch
- **WHEN** a user tabs through the row controls or opens Chats on a touch-only device
- **THEN** the plus is visible and operable with that input method

#### Scenario: Browse historical chats
- **WHEN** a user activates an agent's history toggle or visits historical chats whose agent is unavailable
- **THEN** the history toggle only expands or collapses history
- **AND** unavailable and companion agents have no new-chat action

### Requirement: The row action opens a fresh chat for that agent

Activating the plus SHALL use the same creation flow as choosing that agent from New chat. A successful launch SHALL open a fresh conversation and show it under the agent in Chats.

#### Scenario: Start another conversation from a collapsed row
- **WHEN** the user activates the plus on an agent with collapsed history
- **THEN** a fresh conversation opens and its selected row appears under the expanded agent
- **AND** existing conversations remain available
- **AND** no message is submitted automatically

#### Scenario: Creation is pending
- **WHEN** the user activates a launch control again while creation is pending
- **THEN** the same client issues only one creation request until the attempt settles

#### Scenario: Creation is rejected
- **WHEN** the session service rejects the request
- **THEN** the current conversation and draft remain available
- **AND** an accessible error is shown and the launcher becomes available again
- **AND** keyboard focus is preserved or restored when the launch control remains available

#### Scenario: The user navigates while creation is pending
- **WHEN** the user opens another view before the creation reply arrives
- **THEN** a late reply does not replace that view
