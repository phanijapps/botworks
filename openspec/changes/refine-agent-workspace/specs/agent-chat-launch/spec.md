---
id: openspec.changes.refine-agent-workspace.specs.agent-chat-launch.spec
title: Agent chat launch requirements
type: change
area: openspec
status: active
summary: Make eligible agents easy to identify and start from the Chats sidebar.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Spec Delta

## ADDED Requirements

### Requirement: Make agent status and selection legible

Chats SHALL distinguish current, active and unavailable agents without relying on color. New chat SHALL offer local search over eligible display names and identifiers.

#### Scenario: Find a specialist
- **WHEN** a user enters a substring of a name or identifier amongst eight agents
- **THEN** matching names and available descriptions are readable without splitting into single letters and choosing a match opens exactly one unsent chat

#### Scenario: Dismiss an empty search
- **WHEN** a query matches nothing and the user presses Escape
- **THEN** the chooser closes, focus returns to New chat and the existing draft survives without session creation

#### Scenario: Row state and eligibility
- **WHEN** one agent is working in another chat and an unavailable agent has saved history
- **THEN** the active state has a text equivalent, the current chat remains distinct and history stays accessible without offering launch for unavailable or companion agents
