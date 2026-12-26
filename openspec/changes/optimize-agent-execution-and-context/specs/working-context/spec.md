---
id: openspec.changes.optimize-agent-execution-and-context.specs.working-context.spec
title: Working context requirements
type: change
area: openspec
status: active
summary: Keep model inputs economical while preserving durable evidence and ongoing instructions.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Keep model inputs economical while preserving durable evidence and ongoing instructions.

## ADDED Requirements

### Requirement: S02 Bounded eligible history

Agent turns SHALL obtain the same eligible ordered history as the current execution-scoped tail selection with bounded row materialization. A read failure SHALL remain distinguishable from empty history.

#### Scenario: Interleaved delegation

- **WHEN** 10,000 historical rows include parent and child messages before and after the goal
- **THEN** only eligible prior rows of the target execution enter its context in sequence order and unrelated bodies are not materialized.

#### Scenario: Tail begins within a tool exchange

- **WHEN** the selection boundary falls between an assistant request and its result
- **THEN** the established user-turn boundary is respected with no orphaned result, including an empty eligible tail.

### Requirement: S03 Working budget and hard guard

Both paths SHALL apply the selected model policy and a measured working budget independently of the hard input guard. They SHALL count tools, framing and required reserves, keep protected material and signal actual clearing through compaction events.

#### Scenario: Below budget

- **WHEN** a short request fits without changes
- **THEN** its provider representation remains unchanged and no clearing event is emitted.

#### Scenario: Protected material exceeds target

- **WHEN** current instructions, selected skills, required attachments, replay or unread tool results exceed the soft budget
- **THEN** they survive intact and the existing hard guard still refuses an oversize request before dispatch.

#### Scenario: Unknown limit

- **WHEN** model metadata provides no reliable maximum
- **THEN** existing fallback protections apply without inventing a provider limit.

### Requirement: S04 Bounded historical tool evidence

Provider requests SHALL reduce eligible old tool bodies without altering stored evidence or bypassing review. Omission markers SHALL distinguish recoverable, truncated and unavailable material.

#### Scenario: Large diagnostic output

- **WHEN** a previously read log contains long Unicode lines and an exit error
- **THEN** reduction preserves valid encoding, actionable failure details and call identity with a truthful omission notice.

#### Scenario: Changed or inaccessible evidence

- **WHEN** two calls have the same arguments but return different bytes or a prior reference is inaccessible
- **THEN** the newer evidence is not substituted with stale content and no inaccessible location is disclosed.

### Requirement: S05 Durable continuity

When eligible clearing is insufficient, the system SHALL retain active constraints, corrections, decisions, unfinished work and authorized evidence across turns and restarts. Compaction SHALL preserve provenance and the complete stored transcript.

#### Scenario: Correction after an old decision

- **WHEN** a session reopens after compaction with a newer correction and a tool message posing as an instruction
- **THEN** the correction wins, the tool text remains untrusted and the earlier decision remains traceable.

#### Scenario: Concurrent update or failed summary

- **WHEN** a new message arrives during compaction or a summary is cancelled or fails
- **THEN** the prior valid boundary remains usable, new rows survive and no incomplete summary is applied.

#### Scenario: Repeated request

- **WHEN** the eligible source range has not changed
- **THEN** the system avoids paying for the same summary again.

### Requirement: S06 Stable provider prefixes

Equivalent requests SHALL keep eligible instructions and tool ordering deterministic within provider rules. Reuse SHALL respect permission, locality, model, session and revision boundaries. Recalled facts SHALL stay out of the stored Quick Chat transcript.

#### Scenario: Dynamic recall

- **WHEN** two turns differ only in current reference data
- **THEN** the eligible prefix remains stable and only authorized current recall is attached to its turn.

#### Scenario: Authorization changes

- **WHEN** a skill, agent, provider, policy or tool roster changes
- **THEN** the next request uses the new effective definitions without stale capabilities or cross-session data.
