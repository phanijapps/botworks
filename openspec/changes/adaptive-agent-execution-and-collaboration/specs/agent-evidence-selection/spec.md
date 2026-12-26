---
id: openspec.changes.adaptive-agent-execution-and-collaboration.specs.agent-evidence-selection.spec
title: Agent evidence selection requirements
type: change
area: openspec
status: active
summary: Reduce optional context while preserving authorized facts, corrections and replay.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Reduce optional context while preserving authorized facts, corrections and replay.

## ADDED Requirements

### Requirement: A04 Focused follow-up history

The system SHALL reduce eligible historical input for narrow follow-ups without changing stored transcripts, protected content, tool-call pairing, provider replay or execution isolation.

#### Scenario: Narrow question

- **WHEN** a long conversation includes an old constraint, later correction, one supporting report and many unrelated eligible results
- **THEN** the prepared request preserves the corrected fact, constraint and authorized evidence with lower cumulative estimated input than the matched baseline and no extra round.

#### Scenario: Uncertain scope

- **WHEN** a request compares multiple topics or the required historical dependencies are unclear
- **THEN** the eligible history remains available in order under existing hard limits and no delegated private row is added.

#### Scenario: No safe reduction

- **WHEN** a short request already fits or reducing protected evidence would violate policy
- **THEN** the existing representation or hard refusal remains intact and no false clearing event is emitted.

### Requirement: A03 Scoped compact recall

Automatic recall SHALL restrict evidence to the caller’s authorized realms, preserve provenance and corrections, respect the configured record count and bound the prepared evidence size.

#### Scenario: Conflicting records

- **WHEN** a ward contains a superseded fact and a correction also found through the graph, alongside an unrelated private record from another ward
- **THEN** only the eligible current version is presented once with the applicable date and provenance, without exposing the private record.

#### Scenario: Disabled or unavailable memory

- **WHEN** the agent disables recall or the authorized lookup fails
- **THEN** disabled recall makes no lookup and an error neither broadens the search nor presents a fabricated fact.

#### Scenario: Budget and compatibility

- **WHEN** an oversized record or a newly registered agent exercises the shared path
- **THEN** omissions are truthful, retained records remain intact, and ordinary Quick Chat keeps its own scope and cumulative allowance.
