---
id: openspec.changes.archive.2026-12-13-align-chat-agent-selector.specs.chat-agent-selector.spec
title: Chat agent selector — spec
type: change
area: openspec
status: archived
summary: Keep the agent selector beside New chat visually aligned and usable in the browser and in the desktop app.
tags: [openspec, chat, desktop, wails]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Keep the agent selector beside New chat visually aligned and usable in the browser and in the desktop app.

## ADDED Requirements

### Requirement: Consistent Chats action sizing

The Chats pane SHALL use the same design-system control height for the closed agent selector and the adjacent New chat button. Equivalent Wails and Chrome viewports and appearance settings SHALL produce equivalent row heights.

#### Scenario: Chats pane uses the default UI text size

- **WHEN** the same Chats pane is rendered in Wails and Chrome at the default UI text size and the same viewport dimensions
- **THEN** the closed selector and New chat button each measure 36 CSS pixels high, with their top and bottom edges aligned

#### Scenario: Long agent name at the largest UI text size

- **WHEN** the user selects a long agent name at the largest supported UI text size and resizes the desktop window to its minimum width
- **THEN** the two controls stay aligned and within the pane, the chevron stays visible, and the label remains vertically legible

### Requirement: Native agent selection

The Chats pane SHALL preserve the select control’s native option selection and visible keyboard focus.

#### Scenario: Start a chat with a keyboard-selected agent

- **WHEN** the user tabs to the selector, chooses an agent with the keyboard, and activates New chat
- **THEN** the focused selector has a visible underline and the new chat uses the selected agent

#### Scenario: Choose an agent with the pointer

- **WHEN** the user opens the selector and chooses an agent with the pointer
- **THEN** the closed selector shows the selected agent without an outer outline or highlighted border

### Requirement: Sidebar selection treatment

The Chats sidebar SHALL distinguish the current destination and conversation with a neutral fill and stronger label weight.

#### Scenario: Open Chats

- **WHEN** the user opens Chats or chooses a conversation in its sidebar
- **THEN** the current destination and conversation show their selected state without colored edge stripes
