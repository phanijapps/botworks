---
id: openspec.changes.archive.2026-12-18-add-programmatic-agent-access.specs.programmatic-agent-access.spec
title: Programmatic agent access — spec
type: change
area: openspec
status: archived
summary: Let trusted external programs start and observe Karta work from their own process and recover accepted submissions across connection failures.
tags: [openspec, wards, session, frontend]
updated: 2026-12-19
---
# Programmatic agent access

## Purpose

Let trusted external programs start and observe Karta work from their own process and recover accepted submissions across connection failures.

## ADDED Requirements

### Requirement: Trusted operators can use Karta through SSH

Karta SHALL document access through OpenSSH local forwarding on port 22 while the daemon binds to loopback. The documented setup SHALL carry the existing HTTP API, UI, and SSE and include checks for tunnel access and direct-port reachability.

#### Scenario: An operator connects to a loopback-bound product
- **WHEN** an authorized operator connects using the documented forwarding setup
- **THEN** the operator can load the embedded UI, call the API, and receive session events through the tunnel
- **AND** the daemon's port is unreachable directly from the operator's remote machine

### Requirement: External clients can exchange messages over stdio

The CLI SHALL expose a versioned bidirectional stdio mode for creating or attaching to a session, submitting a text goal, receiving updates, reading its outcome, and cancelling that run. Stdout SHALL contain protocol messages and diagnostics SHALL use stderr.

#### Scenario: A client sends input during a run
- **WHEN** a client submits work and sends another supported request while progress is streaming
- **THEN** the client receives updates and a correlated response without waiting for the first run to finish

#### Scenario: A client cancels a run
- **WHEN** the client requests cancellation of the run it is observing
- **THEN** Karta reports the persisted outcome when the run settles
- **AND** a stale cancellation request cannot stop a later run in the same session

### Requirement: A submission has a durable identity

The daemon SHALL durably associate a client-supplied submission ID with its session, request, and admitted run. An identical retry SHALL return the same admission. Reuse with changed input SHALL return a conflict. A rejected request SHALL have a distinguishable outcome from an accepted run.

#### Scenario: The client loses the acceptance response
- **WHEN** the client reconnects and repeats the same submission for the same session
- **THEN** Karta returns the existing receipt and current run status
- **AND** only one execution is admitted, including when the submissions overlap

#### Scenario: A retry changes the input
- **WHEN** the client resends a submission ID for the same session with different goal text or execution options
- **THEN** the client receives a conflict and no additional execution starts

### Requirement: Accepted work can be observed after reconnect

An accepted run SHALL survive closure of its client connection. A client that reconnects SHALL be able to recover its status and persisted output by submission identity. Replayed persisted events SHALL retain their original identifiers. Karta SHALL report an interrupted execution after daemon restart without automatically replaying it.

#### Scenario: The daemon finishes while the client is disconnected
- **WHEN** the client reconnects after its accepted goal finishes
- **THEN** Karta returns that run's truthful terminal status and its persisted result, if present
- **AND** earlier persisted progress can be replayed and deduplicated by event ID

#### Scenario: The daemon restarts mid-run
- **WHEN** a client reconnects after daemon restart interrupted its accepted run
- **THEN** Karta reports the interruption and any persisted output under the original submission identity
- **AND** retrying the same submission starts no additional execution
