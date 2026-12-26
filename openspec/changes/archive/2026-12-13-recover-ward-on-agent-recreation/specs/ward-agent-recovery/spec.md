---
id: openspec.changes.archive.2026-12-13-recover-ward-on-agent-recreation.specs.ward-agent-recovery.spec
title: Ward agent recovery — spec
type: change
area: openspec
status: archived
summary: Let users recreate an agent when its ward registration, folder, or runtime files survive independently, with an explicit decision before any ward files are replaced.
tags: [openspec, memory, wards, skills]
updated: 2026-12-14
---
# Ward recovery during agent setup

## Purpose

Let users recreate an agent when its ward registration, folder, or runtime files survive independently, with an explicit decision before any ward files are replaced.

## ADDED Requirements

### Requirement: Inspect the chosen ward during setup

Karta SHALL show recovery choices based on the selected ward name, location, and identity before applying folder or agent changes.

#### Scenario: Ward name and folder are both new

- **WHEN** the ward name is unregistered and the selected folder does not exist
- **THEN** the wizard offers its normal create flow

#### Scenario: Ward registration survives but the folder is missing

- **WHEN** the registered path has no folder
- **THEN** Karta offers to recreate the folder at that path under the same ward identity or relink its original folder
- **AND** relinking requires the original ward identity
- **AND** recreation explains that it initializes fresh runtime files

#### Scenario: An existing folder can be reused

- **WHEN** the selected folder is unclaimed or belongs to the requested ward
- **THEN** Karta offers an eligible reuse or initialization action
- **AND** it preserves existing ward instructions, memory, history, and skills when reusing them
- **AND** if the registered folder is missing its ward identity, Karta requires the user to confirm reconnecting that exact folder

#### Scenario: The folder or name belongs to another ward

- **WHEN** the folder has a conflicting or unsafe identity, overlaps another registered ward, or a healthy ward with that name is registered elsewhere
- **THEN** Karta explains the conflict and offers a safe location or existing-ward action
- **AND** no replacement is authorized by the conflict

### Requirement: Confirm ward runtime replacement

Karta SHALL require a separate confirmation before replacing an eligible ward’s entire `.zbot/` directory and SHALL preserve the ward identity when recovering an existing registration.

#### Scenario: Replacement is offered

- **WHEN** a user chooses to replace an existing ward runtime directory
- **THEN** Karta shows the exact path and warns that the entire directory will be replaced, including instructions, memory, daily history, skills, configuration, and any other contents
- **AND** the confirmation identifies the ward’s local directory and explains that the surrounding folder and stored chat sessions are retained

#### Scenario: Replacement is canceled or becomes unsafe

- **WHEN** the user cancels, the inspected folder changes, active work holds the ward lease, or another agent is bound to the ward
- **THEN** Karta leaves the runtime directory and draft intact and reports what needs attention

#### Scenario: Replacement completes

- **WHEN** the user confirms replacement and setup succeeds
- **THEN** Karta publishes a freshly initialized ward runtime with the approved instructions and retains the ward’s registered identity
- **AND** no files outside the selected ward runtime directory are replaced

### Requirement: Carry model policy through ward recovery

Karta SHALL preserve known ward locality and routing on recovery. When a prior policy is unavailable, Karta SHALL treat the registered ward as local-only until the user makes an explicit locality choice.

#### Scenario: Replace a local-only ward runtime

- **WHEN** a ward required local models before the replacement
- **THEN** the fresh runtime continues to require a local model for drafting and new agent sessions

#### Scenario: Draft instructions for an existing or moved ward

- **WHEN** a user tries model-assisted drafting before committing recovery
- **THEN** Karta checks the inspected ward or validated destination’s model policy
- **AND** it blocks remote drafting for a local-only or unresolved policy

### Requirement: Retry an interrupted setup safely

Karta SHALL validate the agent and ward again before mutation and recover interrupted setup without losing the prior ward runtime or applying a confirmed reset twice.

#### Scenario: Agent creation fails after setup starts

- **WHEN** setup fails before the new agent is committed
- **THEN** Karta preserves or restores the previous registry and runtime state
- **AND** leaves the user's draft editable for a retry

#### Scenario: A successful response is lost

- **WHEN** a user retries a setup operation that already completed
- **THEN** Karta returns the existing result without applying the replacement again
