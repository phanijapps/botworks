---
id: openspec.changes.archive.2026-12-18-deliver-and-recover-connector-replies.design
title: Deliver and recover connector replies — design
type: change
area: openspec
status: archived
summary: The connector ledger completes the event with a durable reply reservation as an outbox.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
## Design

The connector ledger completes the event with a durable reply reservation as an outbox. In a separate local transaction it creates the reply and links it to the event through the unique acceptance ID. A crash between these writes leaves the obligation visible for recovery. It derives the job identity from the immutable acceptance ID and the destination from the validated inbound origin. Capacity transfers from the event reservation to its job. Existing settled reservations are reconciled from their keyed answers.

The SQLite adapter implements a transport-neutral job ledger. A claim owns a lease under one authenticated credential, and an identical request recovers the same envelope during that lease. Begin requires a live execution lease and current route, job grant, and worker manifest. A committed report stores its disposition and a digest of the normalized request. Report replay needs the original credential and proof but does not require a new manifest after restart.

Unbegun leases can return to the queue within the execution budget. Expired begun attempts become unknown. A reconciliation lease can only report outcome evidence. An optional operator-configured Ed25519 public key authorizes a synthetic provider evidence method. The provider signs a job and original execution attempt as committed or sealed unsent. Sealing must durably prevent late execution of the old attempt. Absence alone leaves the result unknown. The daemon stores no provider private key and makes no provider calls.

Route and source eligibility are checked before a send begins. Begun work keeps its original outcome even when egress is removed. Connection drain and operator removal follow in Slice 6.
