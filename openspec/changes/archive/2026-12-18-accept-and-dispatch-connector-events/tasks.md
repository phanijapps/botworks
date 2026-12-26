---
id: openspec.changes.archive.2026-12-18-accept-and-dispatch-connector-events.tasks
title: Accept and dispatch connector events — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Add the two Connector Spec v1 event operations to contracts/openapi.yaml, regenerate bindings, and prove the routes are absent from the general daemon listener.
tags: [openspec, connector, wards, providers]
updated: 2026-12-19
---
# Tasks

## 1. Slice 2 — Accept and route events

- [x] 1.1 Add the two Connector Spec v1 event operations to `contracts/openapi.yaml`, regenerate bindings, and prove the routes are absent from the general daemon listener.
- [x] 1.2 Implement bounded, strict event decoding and connection-scoped receipt lookup. Test valid escaped and literal string equality, rejection of an unpaired Unicode surrogate before decoding, negotiated grants, body limits, invalid fields and media types, and credential-only lookup after restart before manifest re-announcement.
- [x] 1.3 Resolve one eligible operator route and derive the stable session binding. Test ambiguous and missing routes, selector-like message text, invalid lead or ward, an existing session with a conflicting assignment, same raw IDs across connections and origins, and missing sender identity.
- [x] 1.4 Define the engine-agnostic ledger contract and implement its local SQLite adapter. Run contract tests for an authorized work item with a non-provider origin, atomic acceptance, duplicate and capacity races, per-session isolation, required reply reservation, retention and fresh internal acceptance identity, and restart recovery. Include a barrier test where applied revocation or manifest narrowing wins before commit, with no receipt or reservation.

## 2. Slice 3 — Dispatch accepted events

- [x] 2.1 Reuse existing research session provisioning and keyed goal admission through a transport-neutral service. Test session creation recovery, assignment mismatch, and existing UI chat and HTTP and stdio goal admission paths.
- [x] 2.2 Wire the daemon dispatcher and persist connector receipt transitions from keyed results. Test FIFO, independent sessions, busy-session recovery, revoked routes, and restart before and after keyed admission. Delete a provisioned session after admission but before reconciliation and verify recovery never recreates it or starts another run.
- [x] 2.3 Prove a synthetic worker event starts its configured lead within the normal Timeline and SSE. Run headless and product conformance, including lost-response lookup, interrupted-run recovery, and checks that job delivery operations remain unavailable. Update operator and product documentation.
- [x] 2.4 Run `task verify` and complete the required read-only implementation review before marking the change done.
