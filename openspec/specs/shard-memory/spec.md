# shard-memory Specification

## Purpose

Memory as a shard: a resource-owning shard whose Off releases what On
acquired. The memory piece is a ROOT provider (Needs nothing); the
distiller is a worker the composition root runs with `Run(ctx)`, not a
piece. *(Amended 2026-12-05 — the proposal said the shard "Needs the
tools slot"; measured, alaya's tool provider implements domain.Provider
directly and imports no tools code.)*

## Requirements

### Requirement: A shard imports zh and itself only

`shards/memory` SHALL import `zbot/zh`, itself, stdlib and third-party
packages (the LadybugDB driver is third-party to the shard, never to zh).

#### Scenario: The closure is clean

- **WHEN** `go list -deps ./shards/memory/...` is inspected
- **THEN** every `zbot/` path is under `zbot/zh/` or `zbot/shard/memory/`

### Requirement: Off releases the database

On SHALL open the memory system and publish it on the `"memory"` slot.
Any failure after the open SHALL close it. Off (the undo) SHALL close it,
releasing the database file lock so a remount — or another process — can
open the same directory.

#### Scenario: A failed publish closes what it opened

- **WHEN** the slot is already bound so the piece's publish fails
- **THEN** the system it opened is closed and reports closed

### Requirement: The embeddings producer is off-with-reason, never a failure

The embeddings piece SHALL succeed whether or not the producer can run.
An unprovisioned machine SHALL yield an active piece publishing "off"
with a reason code; the daemon never downloads.

#### Scenario: Cold cache is a published state, not a failure

- **WHEN** the model cache is absent
- **THEN** the piece is active, the status says off/cold-cache, and no
  network call was made
