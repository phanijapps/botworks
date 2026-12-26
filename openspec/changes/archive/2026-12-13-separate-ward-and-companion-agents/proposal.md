---
id: openspec.changes.archive.2026-12-13-separate-ward-and-companion-agents.proposal
title: Separate ward and companion agents — proposal
type: change
area: openspec
status: archived
summary: Karta currently lists delegation specialists such as Reviewer and Planner alongside agents that can start a conversation.
tags: [openspec, wards, chat, session]
updated: 2026-12-14
---
# Separate ward agents and companions

## Why

Karta currently lists delegation specialists such as Reviewer and Planner alongside agents that can start a conversation. The same definition can appear in **New chat** and take delegated work, which makes it easy to start a session with a specialist intended to work inside another agent's run.

## What Changes

- Introduce two agent types. A ward agent leads a conversation in its assigned ward. A companion performs delegated work inside the caller's session and returns its result there.
- Treat existing agent definitions without a type as companions. The ward-agent directory starts empty until the user explicitly creates and assigns a ward agent. Existing definitions and conversation history are preserved.
- Show only ward agents in the main Agents directory, chat groups, and session launch choices. Keep Quick Chat and its model picker available with an empty directory.
- A ward can use its assigned default when starting a session or running its persistent warden conversation. **New chat** continues to support an explicit selection and shows the new session under the chosen ward agent.
- **BREAKING** Companion names can no longer be used to start or continue a root run, including direct `$agent` calls and scheduled launches. Companion work remains available through delegation and visible in **Work**.

## Capabilities

### New Capabilities

- `ward-agent-roles` defines ward-agent creation and session entry, compatibility for existing definitions and history, and reuse of companions through delegation.

### Modified Capabilities

None in the main OpenSpec directory. This change supersedes the launch behavior described in the archived desktop workspace change.

## Impact

- Agent YAML and the daemon API need an explicit agent type and support for a ward's default agent. Update the API contract before changing either client.
- Session creation, execution preparation, direct invocation, schedules, and delegation need a consistent eligibility decision.
- The desktop and browser clients share changes to the Agents directory, the create form, chat groups, launch choices, and agent suggestions. Existing Work history remains the home for delegated results.
