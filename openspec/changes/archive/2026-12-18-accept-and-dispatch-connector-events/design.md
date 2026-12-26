---
id: openspec.changes.archive.2026-12-18-accept-and-dispatch-connector-events.design
title: Accept and dispatch connector events — design
type: change
area: openspec
status: archived
summary: Registration already keeps connector operations on a generated, separate loopback router.
tags: [openspec, connector, wards, providers]
updated: 2026-12-19
---
# Design

## Context

Registration already keeps connector operations on a generated, separate loopback router. Existing goal submission holds a per-session admission lock, acquires the chat session lease, runs a pinned research session, and reads the durable keyed receipt. Research session creation currently inserts a caller-supplied ID and reports an existing row as a conflict. [Worker registration](../../../../daemon/connectorworker/http.go) · [Keyed admission](../../../../daemon/server/goal_submissions.go) · [Session creation](../../../../engines/einohand/lib/store/session_ensure.go)

## Goals / Non-Goals

**Goals**

- Prove durable intake and one recoverable run admission per accepted synthetic event.
- Preserve the approved worker wire contract and ordinary session behavior.

**Later slices**

- Worker resubmission loops, provider integration, outbound jobs, and external replies.
- A workspace plugin host, a Kanban board, and public agent-tool connector profiles. Existing response rendering stays on the Generative UI contract.

## Internal boundary

The integration worker validates its own wire payload, authenticates the connection, and resolves an authorized target. It passes the ledger an authorized work item with a scoped request identity, resolved target, origin reference, and capacity requirements. The ledger owns atomic acceptance, ordering, and receipts. A contract test with a non-provider origin and no reply reservation verifies that the ledger can operate independently of the integration protocol.

## Decisions

1. **Storage contract for atomic acceptance.** The intake service depends on a narrow connector ledger contract with an atomic acceptance operation and connection-scoped receipt lookup. Acceptance returns a domain outcome such as accepted, identical duplicate, identity conflict, capacity exhausted, or unavailable. The contract exposes no SQL transaction, database handle, or database-specific error. The adapter checks an existing receipt before considering fresh-route validation or capacity, then atomically reserves capacity and writes the receipt and dispatch obligation for a new event. The durable record includes the normalized comparison value, immutable origin, resolved route revision, pinned target, session ID, and acceptance order. Success means the write survives daemon restart. A failed acceptance leaves no partial receipt, obligation, or reservation.
   - **Initial adapter.** Use daemon-owned local SQLite under the connector runtime state directory. SQLite owns its transaction and contention handling. The caller owns authorization and orders the final authority check with the atomic acceptance operation. Existing conversation storage and keyed run receipts stay in the session store. Introduce a second persistent adapter only when needed.
   - **Behavior across adapters.** Run the same acceptance conformance cases through the ledger contract, including concurrent identical and conflicting IDs, capacity races, storage failures, and recovery after reopening storage. Keep pending obligations regardless of settled receipt retention. Release reservations when no eligible reply remains. Preserve the reservation and stable association for eligible output until the reply-job slice takes ownership. Synthetic dispatch conformance uses a route without reply delivery.
2. **Resolve identity at acceptance and preserve it at dispatch.** Reuse normal research session eligibility checks. Derive a stable session ID from an unambiguous encoding of route and revision, connection, provider origin, and verified sender when required. Represent missing optional values explicitly. Before returning a fresh acceptance, verify any existing session has the selected lead, ward, and type. Treat an incompatible same-revision route edit as ineligible for that binding. Store the resolved target at acceptance and recheck its eligibility before dispatch. An event never moves to a replacement target.
3. **Share keyed admission in-process.** Extract the transport-neutral portion of existing goal admission and receipt handling while preserving its HTTP behavior. Give each committed acceptance an immutable internal ID and derive the stable keyed goal submission ID from it. Keep worker-facing dedupe scoped to the retained receipt. If an ID is submitted after retention and newly accepted, it receives a different internal identity and cannot recover an older run. A dispatcher claims the oldest unsettled event for a session and holds the existing session lease through the run. Recovery checks the keyed receipt before applying current policy to still-unadmitted work. A busy session leaves its head event queued. Startup reconciliation preserves interrupted admitted runs. If the engine releases the session lease before recording a terminal outcome, the dispatcher repairs the idle keyed run to interrupted under that lease.
4. **Stage both slices explicitly.** Slice 2 can be verified with dispatch disabled. Slice 3 starts the dispatcher under daemon lifecycle control and uses durable polling or startup scans to recover missed wakeups. The listener remains opt-in and mounts only generated connector operations. Existing run events carry connector-triggered work through the normal Timeline and SSE paths.

## Risks / Trade-offs

- **Failure between connector acceptance and keyed goal admission.** Persist the session identity and submission key before crossing into goal admission. Test process loss before admission, after session creation, and after goal admission before receipt update. Use the existing receipt as the source of truth for admitted runs. Recovery does not require a transaction spanning the two stores.
- **User deletes a session before connector reconciliation.** In Slice 3, persist that the bound session was provisioned and verified before allowing keyed admission. If the provisioned session disappears or its creation identity changes, settle the obligation. Record session removal when a terminal keyed outcome is unavailable. The keyed admission transaction saves compact run identity evidence independent of the session row. When deletion erases the ordinary keyed receipt, the deletion transaction preserves its outcome alongside the run identity. Recovery keeps any recorded terminal status without reopening the session. The connector ledger schedules evidence retirement in the same transaction as the terminal receipt, so the retirement can resume after restart.
- **Stale configuration and concurrency.** Decode the body before taking a commit guard. Serialize final credential, route, and negotiated-grant checks through durable acceptance against applied registration and manifest updates in the same daemon. If revocation wins, leave no receipt or reservation. Recheck policy at dispatch. Test identical and conflicting duplicates under concurrent writes and make receipt lookup work after restart using the current credential before manifest re-announcement.
- **Queue pressure.** Enforce an internal synthetic per-session ceiling alongside the connection ceiling and any required reply reservation in the same atomic acceptance. A full thread can still retrieve a retained receipt. Another thread can accept work while the connection has space. Keep the per-session setting out of the approved v1 wire schema.
- **Provider self-echo.** The optional ignored receipt requires independently verified provider evidence. Initial synthetic intake makes no self-echo inference from event text.
