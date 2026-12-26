---
id: openspec.changes.adaptive-agent-execution-and-collaboration.specs.managed-local-jobs.spec
title: Managed local jobs requirements
type: change
area: openspec
status: active
summary: Track authorized work across cancellation and restart, with local progress and terminal delivery.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Track authorized work across cancellation and restart, with local progress and terminal delivery.

## ADDED Requirements

### Requirement: A09 Owned lifecycle

The system SHALL provide an explicit managed path for authorized local jobs with durable identity, scoped status and cancellation, at-most-once launch per accepted invocation and one authoritative terminal outcome.

#### Scenario: Duplicate admission

- **WHEN** the same accepted tool invocation is delivered twice, including concurrently
- **THEN** one durable job exists and its process starts at most once, while an independent authorized invocation can create another job.

#### Scenario: Restart during launch

- **WHEN** the daemon restarts between intent persistence and confirmation or finds an unverified reused process ID
- **THEN** it reconciles only verified ownership and outcome, otherwise marks the job interrupted without relaunching or signalling an unrelated process.

#### Scenario: Cancellation races with exit

- **WHEN** the owner requests cancellation as a process exits or times out
- **THEN** the verified outcome settles once, platform cleanup runs and late notifications cannot overwrite the outcome.

#### Scenario: Unauthorized access

- **WHEN** a different ward, unapproved companion or revoked owner requests job metadata, evidence or control
- **THEN** the request reveals no private state and cannot affect the job.

### Requirement: A10 Event-driven monitoring

During managed execution the system SHALL provide bounded progress and prompt terminal notification, with zero provider calls solely for waiting or checking status.

#### Scenario: Quiet computation

- **WHEN** a fake local training or export job produces no progress before completing
- **THEN** the process runs once with no inference during the wait, no invented percentage and one terminal outcome available for final evaluation.

#### Scenario: Burst and slow reader

- **WHEN** a job emits thousands of samples while a client is slow or disconnected
- **THEN** intermediate events stay within the documented rate and queue bounds, terminal state persists immediately and replay converges without duplicate effects.

#### Scenario: Failure or cancellation

- **WHEN** a job fails or is cancelled with a wait and live subscribers
- **THEN** waiting resources are released, the correct terminal state survives reconnect and there is no false success or automatic retry.
