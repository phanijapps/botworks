---
id: openspec.changes.refine-agent-workspace.specs.run-inspection.spec
title: Run inspection requirements
type: change
area: openspec
status: active
summary: Help users verify what a run has done and which work remains.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Spec Delta

## Purpose

Help users verify what a run has done and which work remains.

## ADDED Requirements

### Requirement: Reconcile per-turn execution counts

The transcript and corresponding Log turn SHALL report the same tool-step and delegation totals from the same evidence. A delegation counts one distinct root launch, independent of whether the same agent runs again.

#### Scenario: Repeated reviewer
- **WHEN** one turn contains 11 distinct tool results including two launches to the same reviewer plus repeated lifecycle events in the stream
- **THEN** both views show 11 tool steps and 2 delegations, while a distinct-agent count if present is 1

#### Scenario: Reconnect and select history
- **WHEN** events replay and a user opens View log on an older response
- **THEN** the exact turn is expanded once, totals do not increase and session aggregates remain separately labeled

#### Scenario: Incomplete history
- **WHEN** a legacy turn lacks enough identity to distinguish launches
- **THEN** both surfaces omit the uncertain total or mark it unavailable rather than inventing zero or merging by name

### Requirement: Show plan progress and delegated work

A live run SHALL show its recorded current step and completion count, with a readable Log checklist and separately expandable technical detail.

#### Scenario: Running with a plan
- **WHEN** three of five steps have completed and the fourth is active
- **THEN** the conversation shows Step 4 of 5 and 3 completed, the bar reflects three fifths and Log distinguishes completed, current and pending steps in text

#### Scenario: Narrow Log
- **WHEN** a delegated reviewer has a long name and timing and token metrics in a 318 px panel
- **THEN** the name has its own readable line, the task can be expanded and metrics cannot squeeze the name into vertical fragments

#### Scenario: Unplanned or interrupted run
- **WHEN** an unplanned run starts and later fails
- **THEN** Working and View log appear without invented steps, percentages or ETA, then failure replaces live status and no false completion appears
