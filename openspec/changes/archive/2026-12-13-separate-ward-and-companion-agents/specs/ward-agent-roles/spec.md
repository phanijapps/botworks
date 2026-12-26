---
id: openspec.changes.archive.2026-12-13-separate-ward-and-companion-agents.specs.ward-agent-roles.spec
title: Ward agent roles — spec
type: change
area: openspec
status: archived
summary: Define which agents can lead a ward conversation and which agents can take delegated work inside one, while keeping existing definitions and history available.
tags: [openspec, wards, chat, session]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Define which agents can lead a ward conversation and which agents can take delegated work inside one, while keeping existing definitions and history available.

## ADDED Requirements

### Requirement: Existing agents remain available as companions

Karta SHALL support ward agents and companions as distinct agent types. A definition with no explicit type SHALL be treated as a companion regardless of its name, description, or workspace binding.

#### Scenario: Open Karta after upgrade

- **GIVEN** the installation has agent definitions with no explicit type
- **WHEN** the user opens Agents or Chats
- **THEN** those agents are absent from the main directory, chat groups, launch choices, and direct agent suggestions
- **AND** the directory offers Create agent and Quick Chat remains usable with its model picker
- **AND** existing definitions and conversation records are preserved

### Requirement: Ward agents lead ward sessions

Creating a ward agent SHALL require selecting an existing ward. A ward SHALL be able to select a default among its assigned ward agents. A named session SHALL record its ward and agent before it opens.

#### Scenario: Create the first ward agent

- **WHEN** the user saves a valid agent from the Agents directory with a ward selected
- **THEN** the agent appears in the directory and becomes eligible for session launch in that ward
- **AND** the agent appears in the global New chat chooser with its ward identified

#### Scenario: Start a new conversation

- **WHEN** the user chooses a ward agent from New chat or starts a named session from a ward using its configured default
- **THEN** Karta opens exactly one new session assigned to that ward and agent and shows it under the agent in Chats
- **AND** New chat and Quick Chat share one group with matching button dimensions above the session list
- **AND** the Agents section stays visible while expanding or collapsing individual agent histories creates no session

#### Scenario: Use a ward's persistent conversation

- **GIVEN** the ward has a valid default ward agent
- **WHEN** an otherwise unassigned warden conversation starts a new run
- **THEN** the default ward agent leads that run in the existing persistent session
- **AND** prior conversation entries remain intact

#### Scenario: Start with an unavailable assignment

- **WHEN** an explicit agent or ward default is missing, is a companion, or belongs to a different ward
- **THEN** Karta reports the invalid assignment and creates no named session or execution
- **AND** a ward without a configured default can still use the existing unnamed workflow

#### Scenario: Keep the session's ward association

- **WHEN** a ward agent or its companion attempts to change the conversation's ward, or a client tries to detach a named agent session or warden
- **THEN** Karta keeps the ward association in place

### Requirement: Companions run within the delegating session

Karta SHALL allow eligible companions to receive delegated assignments using the caller's session and permissions. A companion SHALL have no direct session launch or root execution path. Ward agents SHALL be excluded from companion selection.

#### Scenario: Two ward agents share a reviewer

- **WHEN** agents in two different wards delegate to the same permitted Reviewer companion
- **THEN** each execution belongs to its own calling session and observes that session's access and delegation rules
- **AND** each parent receives its result and can inspect the assignment and outcome in Work
- **AND** no companion conversation is created

#### Scenario: Attempt to launch a companion directly

- **WHEN** a client names a companion in session creation, a direct invocation, or a scheduled root run
- **THEN** Karta refuses the companion as a root agent before creating a session or execution
- **AND** an existing schedule targeting that companion reports that reassignment is required

#### Scenario: Reopen a historical companion conversation

- **WHEN** the user opens a conversation previously started under a companion
- **THEN** Karta shows the existing transcript and Work history under Other chats
- **AND** the UI explains that new work requires a ward agent or Quick Chat
- **AND** Karta preserves the recorded identity and refuses new executions under the companion in that conversation
