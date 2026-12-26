# Proposal

## Why

The second shard, and the first with a real Off: memory (alaya) holds a
database file and runs an embedding worker. Copying it proves two things
the tools shard could not — a shard that owns OS resources releases them
on unmount. *(Amended 2026-12-05: the proposal said the memory piece
needs the "tools" slot; measured, alaya's tool provider implements
domain.Provider directly and imports no tools code — the memory piece is
a root provider.)* *(Amended: textutil and typeref are copied into the SHARD, not zh —
textutil imports golang.org/x/text and zh is stdlib-only by
constitution; noclobber is not copied at all.)*

## What Changes

- New module `zbot/shard/memory` at `shards/memory/`: `alaya` (the
  memory + knowledge core over LadybugDB), the `Piece` that opens it and
  publishes `*alaya.System` on a `"memory"` slot, and the embeddings
  producer as a second piece on the same shard (publishes its status on
  `"embeddings"`). Copied from `backend/shards/memory` — only the open/
  close/recall/distill paths the piece exercises; the browse/settings
  surfaces stay in the donor until a harness proposal copies them.
- *(Amended 2026-12-05)* `textutil` and `typeref` are copied into the
  **shard**, not zh: textutil imports `golang.org/x/text`, and zh is
  stdlib-only by constitution — admitting "stdlib plus what we need" is
  how a boundary dies. Only the memory shard names them (measured), so
  the by-reference rule puts them here. `noclobber` is not copied at all
  (only config's dependency; config itself is not copied). The distiller
  worker is part of this shard — a worker the root `Run`s, not a piece.
- **The LadybugDB driver stays a third-party dependency** of the shard
  (`third_party/go-ladybug` via `go.work`), never of `zh`.

## Capabilities

### New Capabilities

- `shard-memory`: memory and knowledge as a shard — opened on a slot,
  closed on unmount, the DB lock released.

## Impact

- **Code**: `shards/memory/` (~6,000 LOC copied from ~10,000). Three
  tiny packages added to `zh/`.
- **Boundaries**: 6.2 enforced for `shards/memory`.
- **Risk**: medium — cgo, a vendored driver, and the extension-loading
  path (`~/.lbdb`) are carried as-is; the conformance seed path is the
  integration proof.
