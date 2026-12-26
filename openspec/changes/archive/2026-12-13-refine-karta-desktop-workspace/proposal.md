---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.proposal
title: Refine karta desktop workspace — proposal
type: change
area: openspec
status: archived
summary: The desktop design brief found that ordinary replies compete with framing, status labels, and utility controls.
tags: [openspec, memory, chat, session]
updated: 2026-12-14
---
# Proposal

## Why

The [desktop design brief (`../../../docs/design-docs/karta-desktop-design-brief.md`) found that ordinary replies compete with framing, status labels, and utility controls. Quick Chat gives a user with no configured model several instructions and no clear action where sending is blocked. The brief also found that Schedules silently drops selected agent and model values, opens the wrong history, and leaves keyboard focus on the launcher when opening the creation dialog.

## What Changes

- Redesign Chats around the conversation. Keep Quick Chat easy to find, pair New chat with its agent chooser, and make Work available from the relevant turn.
- Give the Agents directory readable rows and a compact creation form with the authored YAML a disclosure away.
- Apply the same page, row, and dialog patterns to Schedules, Memory, and Settings. Fix schedule assignment, history, dialog behavior, and error feedback using the existing API.
- Deliver in that order. Use the [Chats mockup](reference/chats.png) and [New Agent mockup](reference/new-agent.png) as visual references for the first two phases.

## Capabilities

### New Capabilities

- `desktop-chats` covers the desktop shell, conversation, model setup, and run inspector.
- `agent-directory-and-creation` covers browsing, launching, creating, and configuring agents.
- `schedule-workspace` covers reliable schedule configuration and run history.
- `memory-and-preferences-workspace` covers Memory search and Settings within the shared page system.

### Modified Capabilities

The repository keeps prior spec deltas in the archive. This change records its requirements in the four deltas above.

## Impact

The change touches the Svelte shell, shared design tokens and controls, and the Chats, Agents, Schedules, Memory, and Settings features. It uses the existing Wails window and daemon contract. The current agent YAML definitions, UI preferences, session identifiers, and run history continue to work.
