---
id: docs.architecture.decisions.adr.006-persist-before-streaming
title: Persist the work before streaming it
type: adr
area: architecture
status: active
summary: An event is appended before it is published; SSE replay reads the same durable record, and transient live output is never the history.
tags: [architecture, timeline, session]
updated: 2026-12-23
---
# ADR 006: Persist the work before streaming it

**Status:** accepted

## Context

Streaming tokens to a window before the record exists makes the live frame the only copy: a crash between the two loses the work.

## Decision

Chat appends every row before publishing it — intent before execution, the answer before the stream boundary — and the event bus persists each event to the Timeline before it streams. The session event endpoint subscribes to live events before replaying durable ones and sends a `replay_done` boundary between them. Volatile deltas are reconciled to the persisted transcript when the exchange ends.

## Consequences

A client that reconnects sees exactly what happened. The cost is a durable write per step, paid deliberately.

## Sources

[The design choices](../../../ux/ux.md), "Persist the work before streaming it"; the constitution, Global Rule 4.
