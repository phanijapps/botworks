---
id: openspec.changes.archive.2026-12-14-fix-chat-stop-run-lifecycle.specs.chat-stop-run-lifecycle.spec
title: Chat stop run lifecycle — spec
type: change
area: openspec
status: archived
summary: Keep the composer consistent with the selected conversation's current run and make Stop safe to use across views, tabs, and sequential turns.
tags: [openspec, prompts, chat, session]
updated: 2026-12-19
---
# Spec Delta

## Purpose

Keep the composer consistent with the selected conversation's current run and make Stop safe to use across views, tabs, and sequential turns.

## ADDED Requirements

### Requirement: New sessions start idle

Creating or opening a chat SHALL leave the composer idle until a run is admitted. A legacy open or interrupted execution without a current cancellation owner SHALL leave Stop hidden.

#### Scenario: Starting an agent chat

- **WHEN** the user starts a new agent or research chat
- **THEN** the session opens with the normal Send affordance and no Stop
- **AND** the immediate roster and state reads report no running work from session creation

#### Scenario: Reopening a session

- **WHEN** the selected session has no live run, including a legacy empty shell or a previously terminal conversation
- **THEN** Stop remains hidden and the user can submit a valid new message

### Requirement: Stop reflects the current cancellable run

The composer SHALL show Stop only for a run in the current session that can still accept cancellation. Submission, transcript synchronization, and an ordinary Quick Chat exchange SHALL remain distinct from run cancellation.

#### Scenario: Submit and admission

- **WHEN** the user submits a valid agent or research message
- **THEN** the composer may show starting feedback while admission is pending
- **AND** Stop appears after admission makes the run cancellable
- **AND** invalid input, rejected admission, and ordinary non-cancellable Quick Chat exchanges do not show Stop

#### Scenario: Terminal run and slow transcript refresh

- **WHEN** the current run completes, fails, is cancelled, is interrupted, or ends in a partial result
- **THEN** Stop disappears promptly, including while the transcript is still refreshing
- **AND** a later message can start a new run and show Stop for that run

#### Scenario: External run and navigation

- **WHEN** a cancellable run for the selected session is started by another client or the user returns to an already active session
- **THEN** fresh daemon state can show Stop without a local send
- **AND** replayed frames, delayed responses, another session's run, and stale liveness after a disconnect cannot enable Stop
- **AND** reconnecting restores the correct action from fresh state

### Requirement: Stop targets one run

The composer SHALL guard Stop with the identity of the current attempt and prevent repeated clicks while the cancellation outcome is pending.

#### Scenario: Cancellation races with a newer attempt or navigation

- **WHEN** a Stop arrives after its target ended or after a newer attempt starts
- **THEN** the newer attempt continues
- **AND** the composer refreshes state without applying the old outcome to the newly selected session or run

#### Scenario: Stop accepted, refused, or disconnected

- **WHEN** the user requests Stop and the daemon accepts it
- **THEN** the action is unavailable while cancellation drains and remains hidden when that run ends
- **AND** after a refusal or lost response, a fresh state check can restore Stop only for the same still-cancellable run
