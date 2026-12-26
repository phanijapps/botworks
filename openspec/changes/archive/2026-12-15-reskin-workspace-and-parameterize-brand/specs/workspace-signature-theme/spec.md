---
id: openspec.changes.archive.2026-12-15-reskin-workspace-and-parameterize-brand.specs.workspace-signature-theme.spec
title: Workspace signature theme — spec
type: change
area: openspec
status: archived
summary: Give the browser and native desktop workspace a recognizable appearance while retaining the app's existing model, chat, navigation, and result workflows.
tags: [openspec, chat, session, desktop]
updated: 2026-12-19
---
# Spec Delta

## Purpose

Give the browser and native desktop workspace a recognizable appearance while retaining the app's existing model, chat, navigation, and result workflows.

## ADDED Requirements

### Requirement: The signature appearance matches the approved workspace
Karta SHALL render the signature theme with the approved dark navigation, warm light reading surface, distinct result header, and quiet side panels. The workspace layout SHALL keep its existing interactive destinations and native window behavior.

#### Scenario: A completed agent chat opens in the signature light theme
- **WHEN** a completed agent conversation is displayed at the reference desktop size
- **THEN** navigation, the chat list, conversation, result, composer, and Work panel follow the approved visual reference
- **AND** the model picker, conversation actions, sidebar controls, and status remain reachable

#### Scenario: A browser viewport cannot dock Work
- **WHEN** the window narrows below the Work docking range
- **THEN** Work remains available through the existing drawer interaction and the conversation stays readable without page-level horizontal overflow

### Requirement: Appearance changes preserve workspace operations
The reskin SHALL preserve current chat, model selection, agent configuration, navigation, result viewing, and Work interactions in the browser and native desktop client.

#### Scenario: An agent chat has a pinned model
- **WHEN** a pinned agent chat opens and the user selects an available session override
- **THEN** the current precedence rules determine the effective model and the interface accurately shows the result
- **AND** switching to another conversation does not carry an override across sessions

#### Scenario: New chat chooser is dismissed
- **WHEN** a user opens and exits the existing chooser without choosing
- **THEN** no conversation is created and focus returns to New chat

#### Scenario: A running agent becomes terminal
- **WHEN** a stoppable run completes, fails, is interrupted, or is cancelled
- **THEN** Stop disappears according to the existing run state rules

#### Scenario: A saved result is reopened
- **WHEN** a conversation replays a card from an earlier turn
- **THEN** the written answer and result remain readable and available card controls still work

### Requirement: Themes independently style the workspace surfaces
The appearance system SHALL support distinct navigation, conversation, result, and inspector roles with light and dark variants. Existing saved theme and font preferences SHALL remain valid.

#### Scenario: A user chooses a theme or scheme
- **WHEN** the user changes appearance or follows an operating system scheme change
- **THEN** the selected theme applies across the workspace and the configured preference survives reopening

#### Scenario: The user chooses High Contrast
- **WHEN** High Contrast is selected or already saved
- **THEN** navigation, action, selection, and focus states stay distinguishable and accessible
