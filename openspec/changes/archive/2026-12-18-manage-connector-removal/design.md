---
id: openspec.changes.archive.2026-12-18-manage-connector-removal.design
title: Manage connector removal — design
type: change
area: openspec
status: archived
summary: The general loopback API requires the configured operator token.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
## Design

The general loopback API requires the configured operator token. Its preview names affected connections, routes, launch registrations, job counts, and cleanup resources. A revision binds the request, registration snapshot and scoped work assessment. Apply verifies it inside the transaction. Keep operator-authored files intact and store effective cutoffs, association tombstones, and idempotent operation results in the connector ledger.

Ledger cutoffs share the worker authority lock. A paused connection can use a fresh generation to re-enable. An app pause blocks future accounts until explicit app enable. Operator management remains available when the worker listener is off, and admission recovery blocks new starts in that posture. Disconnected connection IDs and removed apps and launch registrations remain retired. Uninstall requires inactive referring connections and leaves account configuration, external files, and conversations in place.

On cutoff, terminally cancel unbegun delivery and shorten begun execution leases to the earlier of their original expiry and the bounded drain. Only the originally authenticated, still-present worker credential may submit an execution outcome for an attempt captured at cutoff. Late or hard-revoked attempts remain available as unknown in retained operator counts. Existing keyed agent outcomes reconcile normally. Operator-provided authoritative evidence can resolve a fenced unknown job without requeueing it.

Separate local success from optional approved provider cleanup. A synthetic cleanup adapter first inspects a scoped resource and retries only when authoritative lookup confirms it is present. Unknown cleanup remains visible. Retry revalidates resource ownership and sharing. The production daemon reports manual cleanup when a provider adapter is unavailable. Cli commands use generated bindings. Purge requires a disabled or retired identity, explicit preview confirmation, and zero unsettled work.
