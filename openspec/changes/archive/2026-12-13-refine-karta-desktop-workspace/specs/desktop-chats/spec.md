---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.specs.desktop-chats.spec
title: Desktop chats — spec
type: change
area: openspec
status: archived
summary: Make the conversation and the work behind it easy to follow across the browser and the desktop window.
tags: [openspec, memory, providers, chat]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Make the conversation and the work behind it easy to follow across the browser and the desktop window.

## ADDED Requirements

### Requirement: Chats navigation and conversation focus

The workspace SHALL keep Chats, Agents, Schedules, and Memory as primary destinations, with Quick Chat and agent-grouped history in Chats. The selected destination and conversation SHALL use neutral fill and visible label or icon emphasis.

#### Scenario: Start an agent conversation

- **WHEN** the user activates New chat and chooses an agent
- **THEN** Karta immediately creates and opens a conversation assigned to that agent and expands their sidebar history to show the conversation
- **AND** opening or dismissing the chooser creates no conversation

#### Scenario: Start a chat without an agent

- **WHEN** the user activates New chat and chooses No agent
- **THEN** Karta creates and opens an unassigned conversation
- **AND** the chooser and its choices are keyboard-accessible in Wails and Chrome

#### Scenario: Browse an agent's existing conversations

- **WHEN** the user activates an agent row in Chats
- **THEN** the row expands or collapses the agent's history without creating a conversation or changing the current conversation
- **AND** activating a conversation in the expanded group opens that existing conversation
- **AND** creating a conversation from New chat expands the corresponding agent group

#### Scenario: Read an ordinary reply

- **WHEN** a normal assistant reply completes
- **THEN** its body appears directly in the conversation with the agent identity where available, without decorative answer or narration badges
- **AND** interrupted or partial results retain an explicit state where applicable

#### Scenario: Resize with the Work panel open

- **WHEN** the desktop window is reduced to 960 × 640 or the browser narrows to 390 CSS pixels
- **THEN** the active conversation title and composer remain visible, secondary actions can be reached in overflow, and the Work panel yields space to the conversation without horizontal page overflow

### Requirement: Model setup at the composer

Quick Chat SHALL show a state-specific action beside the composer when sending is blocked and SHALL keep the working composer ready when a model is selected.

#### Scenario: No provider is configured

- **WHEN** Quick Chat has no configured provider or usable model
- **THEN** a composer-adjacent action opens provider setup or model selection as appropriate to the known state

#### Scenario: Model inventory is temporarily unavailable

- **WHEN** loading the model inventory fails
- **THEN** the composer explains the failure and offers a retry without treating the failed lookup as an empty catalog

### Requirement: Inspect work from a turn

The transcript SHALL provide a labeled View work action for turns with recorded run details.

#### Scenario: Review a failed delegation

- **WHEN** the user opens View work from a turn with a failed delegation
- **THEN** the existing Work inspector shows that turn's available steps, tool activity, delegation outcomes, and timestamps
- **AND** dismissing the inspector returns focus to the opener and keeps the reader at the same turn
