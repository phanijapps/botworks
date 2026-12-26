---
id: openspec.changes.archive.2026-12-18-add-scoped-connector-actions.design
title: Add scoped connector actions — design
type: change
area: openspec
status: archived
summary: The connector worker contract currently offers reply jobs with durable claim, begin, result, lease expiry, reconciliation, and lifecycle fences.
tags: [openspec, connector, wards, hooks]
updated: 2026-12-19
---
## Context

The connector worker contract currently offers `reply` jobs with durable claim, begin, result, lease expiry, reconciliation, and lifecycle fences. The design contract already reserves an action job addressed by the originating tool invocation. The current run capability bridge mediates Karta commands under an execution identity. Slice 9 joins those seams in the daemon and keeps provider runtimes outside the Go process. [Connector contract](../../../../docs/architecture/design/connector-contract.md#outbound-jobs-and-outcomes) · [Run capability dispatch](../../../../engines/einohand/capability_dispatch.go)

## Goals / Non-Goals

- Prove a read and the write-denial boundary through a real product run and a separate simulated provider worker.
- Share job fencing, deadlines, bounds, and lifecycle checks with replies. Preserve existing reply recovery rules and worker compatibility.
- Defer successful writes, provider-specific reconciliation for actions, live egress, Settings, and new transports.

## Decisions

### Trusted catalog and grants

Store action definitions with the trusted connector registration. Each entry pins the action identifier, version, effect class, input and result schemas, and byte limits. Use the repository's JSON Schema profile with bounded payloads and locally approved schema references. The worker publishes action identifier and version pairs. Karta intersects them with the registration and exposes action jobs only after negotiation. Old manifests omit action fields and receive the established reply shape.

An exact grant binds the calling agent, connection, version, and permitted provider scope. A route for an inbound event or reply conveys no action grant. The run bridge derives the actor, root and current execution, and ward policy from trusted context. The model supplies an operation selector, an operator-approved target alias, and input data. The daemon resolves those values and ignores any attempt to supply a different actor or override resolved account identity. A child needs a direct grant and remains bounded by the root execution's permitted scope. A local-only ward cannot invoke a live action. The simulated fixture uses local data only.

### Admission and worker execution

Validate input and resolve the grant, trusted scope, caller lifetime, and compatible worker before admission. Persist a snapshot of the exact connection generation, action and schema version, grant revision, deadline, and canonical request. Use the daemon-issued execution and tool-invocation identifiers as the unique replay key. The same logical invocation recovers the original job. A conflicting binding or changed payload fails. Separate user or model invocations receive distinct identities. Queue pressure is bounded using connection and execution limits.

Reuse the job primitives and keep the write from SQLite-specific SQL out of run and worker authorization logic. Add a discriminated action envelope alongside the existing reply shape. Claim only eligible work for the worker's account and negotiated version. Check the pinned authorization again at begin. Cap the lease by the job deadline. Persist begin before admitting one provider call. Unbegun expiry can return to the queue within budget; begun reads never return to the execution queue automatically.

### Result and lifecycle

Accept typed success from the exact execute lease, using the pinned result schema and negotiated byte ceiling. Persist valid results and their report acknowledgment together. A malformed success settles the attempt with a stable invalid-result failure, without storing its body. Keep provider values out of logs, status responses, and audit metadata. Return the typed result through the originating capability call and use the normal tool and hook timeline events, with bounded structured status metadata.

The daemon may accept a terminal receipt for the exact begun attempt during an authorized drain. Revocation, cancellation, and deadline expiry cut off result disclosure. Keep a separate result retention rule tied to the execution and settle a begun read whose output never arrives as `result_unavailable`. This records that Karta has no result and makes no assertion about whether the read occurred. Keep effectful reply reconciliation and purge blocking intact. Slice 9 has no provider call path for successful writes.

### First proof

Register `records.lookup` version 1 for one account and one collection. Its input names a record ID. Its result returns a small typed record. Register a distinct simulated `records.create` action as a denied-write fixture. Assert normal caller-visible denial and zero jobs and provider invocations for that write. Add two accounts and delegated execution checks to prove that aliased IDs and inherited context cannot cross the grant boundary.

## Risks / Trade-offs

- Adding optional wire fields to an existing version can break strict clients if they see new shapes. Gate action advertisement and delivery through explicit negotiation and run the existing Python and Node worker fixtures.
- A running provider call may outlive local authorization. Prevent new begin authorizations, withhold sensitive results after cutoff, and accept only the previously authorized outcome within the drain window.
- An automatic retry could repeat a provider operation after a lost result. The first profile recovers durable reports and leaves a fresh read to a new authorized invocation.
- A trusted worker can misuse its OS privileges or provider token outside Karta. The simulator proves mediated authorization and transport behavior. A live action requires an approved provider, capability scope, and egress policy.
