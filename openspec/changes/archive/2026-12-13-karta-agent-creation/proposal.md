---
id: openspec.changes.archive.2026-12-13-karta-agent-creation.proposal
title: Karta agent creation — proposal
type: change
area: openspec
status: archived
summary: Karta already supports Quick Chat and agent creation.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-14
---
# Proposal

## Why

Karta already supports Quick Chat and agent creation. Hermes Desktop provides a useful structure for tying them together. Chats is where conversations happen, and Agents is where the roster is managed.

## What Changes

- Put Chats, Agents, Schedules and Memory in the main sidebar, with Settings at the bottom.
- Give Chats its own sidebar with Quick Chat, a New chat action, and conversations grouped under their agents.
- Remove ward controls and the separate New Research action from the UI. Keep existing conversations in Chats and preserve saved workspace bindings.
- Give Agents a full-width roster. Each agent opens its details, and Create agent opens a dialog over the roster.
- Show Name, Display name, Description and System prompt beside a live YAML preview and the agent’s Chats identity. Put model and runtime configuration under Advanced.
- Make the refreshed screens use the shared theme registry so future palettes can ship through Settings without screen-level changes.

## Capabilities

### New Capabilities

- `agent-creation` covers the roster, creation dialog and navigation between agents and their chats.

### Modified Capabilities

None.

## Impact

The roster and dialog reuse the existing agent API. Reopening a conversation with its original agent requires durable session ownership. Quick Chat keeps its existing model picker and send flow. Theme selections use the existing daemon preferences contract.
