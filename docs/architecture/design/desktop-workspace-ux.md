---
id: docs.architecture.design.desktop-workspace-ux
title: Karta desktop workspace
type: design
area: architecture
status: active
summary: The UX design for the desktop workspace — the surfaces, their states and how a person moves between them.
tags: [reference, memory, wards, chat, session, timeline]
updated: 2026-12-14
---
# Karta desktop workspace

**UX design for review.** [Mac-style Chats mockup](../../ux/mockups/captures/karta-simple-chats-mockup.png)

Open Karta to **Chats**. The left navigation has **Chats**, **Agents**, and
**Settings**. Chats has one list panel with **New chat**, an agent picker,
and expandable agent groups with their conversations nested underneath.
The conversation takes the main area. Work opens when the user selects it
or inspects a run from the transcript. This follows the chat hierarchy in
the Hermes Desktop reference.

## Chats

- **New chat** uses the agent visible in the picker. People can choose
  another agent or the default before they send. A model or agent that
  cannot use the requested workspace gets a clear explanation before work
  starts.
- Each agent group lets people reopen its known conversations. Chats without
  reliable agent attribution are still accessible under **Other chats**.
  Switching chats preserves drafts and leaves running work in its original
  conversation.
- Show a ward next to the agent in the conversation only when it provides
  useful workspace context. **Ward** is Karta’s term for the workspace
  that holds the work. The chat stays the place to ask a question, give an
  agent a task, and come back to the outcome.
- Work shows steps, tool calls and outcome for the selected chat. It
  opens beside the conversation and keeps the draft and reading position
  intact.

## Agents and Settings

**Agents** lists configured agents and provides **New agent** and **Configure**.
The agent editor holds its instructions, model and workspace. A configured
workspace can be a ward, a folder, or unset. Settings retains access to
managing wards, schedules and memory. Those tools stay available from
secondary entry points while chats remain the focus of the desktop shell.

## What the data must support

- Group chats by confirmed agent identity. The current launcher holds its
  selected agent in view state, while the daemon records agent attribution
  on runs. Persisting a preferred agent for an entire chat needs a contract
  decision.
- Show the confirmed ward when available. A configured agent can bind its
  ward when a run starts. Starting an arbitrary new chat in a particular
  ward needs explicit daemon support before the UI promises that binding.
- Reflect running state from the session roster and selected session’s
  Timeline. Changing the selected chat never moves a running job or
  changes where it executes.

[Karta API contract](../../../contracts/openapi.yaml) ·
[Current agent launcher](../../../agent-jk/ui/src/app/App.svelte) ·
[Agent workspace binding](../../../engines/einohand/run_prepare.go) ·
[Hermes Desktop design](https://github.com/NousResearch/hermes-agent/blob/f4affc580d2df8a28cb18286d6f5abf7e00dcec9/apps/desktop/DESIGN.md)
