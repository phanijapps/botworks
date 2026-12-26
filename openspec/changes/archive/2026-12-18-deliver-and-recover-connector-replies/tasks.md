---
id: openspec.changes.archive.2026-12-18-deliver-and-recover-connector-replies.tasks
title: Deliver and recover connector replies — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Adopt and generate the approved job operations on the dedicated worker listener.
tags: [openspec, providers]
updated: 2026-12-19
---
## 1. Slice 4 — Deliver replies

- [x] 1.1 Adopt and generate the approved job operations on the dedicated worker listener.
- [x] 1.2 Persist one same-origin reply with its event receipt and recover existing reservations.
- [x] 1.3 Implement fenced claim, begin, lookup, result acknowledgement, and normal fake-provider delivery.

## 2. Slice 5 — Recover uncertain delivery

- [x] 2.1 Implement expiry, evidence-verified reconciliation, attempt limits, and durable report replay.
- [x] 2.2 Test the fake-provider happy path and process loss boundaries, and document operator recovery.
- [x] 2.3 Complete read-only review and run task verify.
