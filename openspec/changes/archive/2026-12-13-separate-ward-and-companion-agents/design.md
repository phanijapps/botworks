---
id: openspec.changes.archive.2026-12-13-separate-ward-and-companion-agents.design
title: Separate ward and companion agents — design
type: change
area: openspec
status: archived
summary: The agent registry loads YAML definitions with optional workspace bindings and delegation hints.
tags: [openspec, wards, chat, session]
updated: 2026-12-14
---
# Design

## Context

The agent registry loads YAML definitions with optional workspace bindings and delegation hints. Session creation currently accepts any registered agent name, and root preparation can follow that definition's ward binding. Warden creation has an existing persistent session identity. Delegation already records child executions under the caller's session and streams their lifecycle to Work. The frontend currently shares the agent roster between the directory, sidebar, composer, and Schedules.

## Goals / Non-Goals

- Keep one registry, one conversation store, and one delegation lifecycle. Give each client a consistent view of what can run at each entry point.
- Keep the ward vault user-owned and use existing ward resolution and execution policy. Companion management screens, cross-ward agent assignments, and new navigation destinations are outside this change.

## Decisions

### One role on each definition

Add an explicit type with `ward` and `companion` values to Agent YAML and the generated API. Resolve an omitted type to `companion` when loading. The read API returns the effective type so clients share the server's classification. Ward-agent creation requires an existing ward and explicit `ward` type. The main Agents form creates ward agents, while companion definitions remain configurable through the existing YAML and API paths. Role selection stays independent of the description's routing hint.

### Ward defaults belong to agent configuration

Keep the ward binding and optional default marker on the ward agent's daemon-managed definition. Validate that each ward has at most one default. For manual YAML edits producing duplicate defaults, surface a configuration error and leave default resolution unavailable until corrected. The global picker identifies an agent's ward and passes the explicit selection to session creation. Within a ward, use its configured default when the user requests a named session without choosing an agent. Resolve a warden's valid default at the start of each otherwise unassigned root run, preserving its session ID and the agent identity already recorded on earlier turns.

### Validate eligibility before starting work

Use a shared registry eligibility decision for explicit session creation, direct and resumed runs, and schedules. Verify the ward and agent together, and persist both atomically when creating a named conversation. A ward agent needs a compatible ward context for direct invocation. Preflight schedules before allocating a new session and make incompatible existing schedules report an actionable outcome while keeping their configuration and history. A failed association leaves the store untouched.

For delegation, intersect the existing offered roster and caller policy with companion type, and enforce the same decision when a caller requests a named child directly. Keep the current child execution, result, cancellation, and Timeline paths. Reusing a companion applies the caller's effective ward and permissions on each execution.

### Share visibility rules across the UI

Derive a ward-agent view from the generated roster for the directory, launcher, agent history, and schedule choices. In a ward context, direct suggestions use the eligible local set. Reuse Other chats for historical companion conversations with their original transcript and Work entries. Explain the launch restriction there and link to the normal chat flow. The Agents empty state leads to a creation form with a ward selector. Show the missing-ward state if none is available, using the existing ward configuration workflow.

## Risks / Trade-offs

- Existing clients can remember an agent after a registry reload. Validate the effective type at the server when accepting work and return an actionable error.
- A removed ward or invalid default could leave a launch path ambiguous. Refuse explicit invalid assignments and preserve unnamed ward workflows for wards that have no default.
- Definitions without a type change launch eligibility on upgrade. Keep their YAML and recorded history as-is and require an explicit ward agent for future named work.

## Migration Plan

Deploy the API, engine, and embedded clients together. Load untyped definitions as companions without rewriting their YAML. Store new typed definitions and validate both upgraded and fresh installations with zero ward agents. Existing conversations and schedule histories retain their IDs. A rollback to a binary with the older strict YAML decoder needs a backup of agent definitions from before writing new type and default fields.
