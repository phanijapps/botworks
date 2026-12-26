---
id: openspec.changes.archive.2026-12-14-adopt-eino-adk-for-agents.specs.agent-execution.spec
title: Agent execution — spec
type: change
area: openspec
status: archived
summary: Define how Karta runs existing conversations, loads skills into a run, and executes companion tasks within the parent session’s permissions and lifecycle.
tags: [openspec, memory, wards, skills]
updated: 2026-12-19
---
# Agent Execution

## Purpose

Define how Karta runs existing conversations, loads skills into a run, and executes companion tasks within the parent session’s permissions and lifecycle.

## ADDED Requirements

### Requirement: Existing sessions continue through the same clients
Karta SHALL run new turns and follow-ups through the existing endpoints, using the stored session, messages, selected agent and model policies. The model SHALL receive the existing `bash` tool schema as its sole tool.

#### Scenario: Resume an existing ward conversation
- **WHEN** the user sends a follow-up in a saved ward-agent chat
- **THEN** the turn uses the same session, applicable ward instructions and MEMORY.md, and configured agent policy
- **AND** prior messages remain readable and completed tool calls are not executed again

#### Scenario: Start Quick Chat
- **WHEN** the user selects a model and sends a Quick Chat message
- **THEN** the existing Quick Chat flow streams the reply with that model and does not inherit an unrelated ward’s inputs

### Requirement: Eligible skills load by name
The runtime SHALL expose `karta skill load <name>` through its existing tool policy. It SHALL use the same eligible inventory and precedence for listing, searching, and loading. The runtime SHALL provide skill names and descriptions for discovery and supply a skill’s instructions only after it is loaded.

#### Scenario: Ward agent loads a skill
- **WHEN** a skill-enabled agent asks to load a skill available to its current ward
- **THEN** the runtime returns its instructions and records a skill load in the existing durable tool and timeline records

#### Scenario: Personal and ward skills share a name
- **WHEN** an eligible skill name exists in both the personal and current ward inventories
- **THEN** list, search, and load resolve to the personal skill under the existing precedence rule

#### Scenario: Skill is unavailable
- **WHEN** the model requests a disabled, person-only, missing, or out-of-scope skill, or supplies a path as a name
- **THEN** the runtime returns a typed refusal with no skill contents and can continue the run

### Requirement: Eligible companions execute within the parent run
Karta SHALL make eligible companion agents available through its existing delegation verbs. A child SHALL receive the delegated task and applicable instructions, use the parent’s model binding, and operate within the intersection of parent and companion permissions. A companion SHALL have its own execution context and no independent chat entry.

#### Scenario: Parent delegates a review
- **WHEN** a ward agent starts an eligible reviewer and obtains its result through the delegation verbs
- **THEN** the reviewer receives the task and applicable instructions without the full parent transcript
- **AND** the result goes back to the parent and the child’s work is recorded under the parent’s delegation

#### Scenario: Delegation is refused
- **WHEN** the caller requests an ineligible agent, exceeds the child limit, or attempts another delegation from a companion
- **THEN** the runtime returns a typed refusal and starts no child

#### Scenario: Local-only parent delegates
- **WHEN** a local-only ward agent delegates work
- **THEN** the child inherits the parent’s local-only binding and ward scope
- **AND** attempts to widen that scope or route the task to a nonlocal model are denied

### Requirement: Every run reaches one durable terminal outcome
Karta SHALL preserve cancellation, deadlines, budgets, hook decisions, and event ordering. Completion SHALL follow durable writes and child and tool cleanup. A child failure SHALL be reported through the delegation result in the existing contract.

#### Scenario: Stop a run with active work
- **WHEN** the user stops a run with a streaming model, running tool, or active child
- **THEN** active work is cancelled and cleaned up before the parent emits one terminal outcome
- **AND** later client reconnects show the same final status

#### Scenario: Child fails or times out
- **WHEN** the child fails or reaches its deadline before the parent does
- **THEN** the child records one terminal outcome and the parent can consume the failure result and decide whether to continue

#### Scenario: Durable write fails before completion
- **WHEN** Karta cannot persist a required write while processing a run
- **THEN** the run terminates as failed and does not publish success
