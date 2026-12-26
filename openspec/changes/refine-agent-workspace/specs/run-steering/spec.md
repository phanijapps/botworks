---
id: openspec.changes.refine-agent-workspace.specs.run-steering.spec
title: Run steering requirements
type: change
area: openspec
status: active
summary: Let users redirect live work without confusing it with sending a new message.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Spec Delta

## Purpose

Let users redirect live work without confusing it with sending a new message.

## ADDED Requirements

### Requirement: Distinguish steering from a new message

Only a confirmed steerable execution SHALL accept Queue instruction. Dispatch, receipt, withdrawal and termination SHALL reflect the targeted run and recorded outcomes.

#### Scenario: Queue and withdraw
- **WHEN** an eligible text instruction is queued and the user successfully withdraws it
- **THEN** the pending text and Withdraw action clear after confirmation, the run continues and the instruction is not sent as a follow-up

#### Scenario: Dispatch wins the race
- **WHEN** delivery happens before a withdrawal completes
- **THEN** the UI reconciles with the recorded state, removes ineligible actions and never claims withdrawal or compliance

#### Scenario: Run ends first
- **WHEN** the targeted run ends before delivery
- **THEN** the user can recover eligible content into the originating draft without replacing newer text, targeting a successor run or automatically sending

#### Scenario: Stop or switch
- **WHEN** a user switches sessions during a cancellation request
- **THEN** Stop run applies only to the captured cancellable execution and disappears on terminal state, with no control or pending message leaking into another session
