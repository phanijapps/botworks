# Proposal

## Why

The tools shard (next proposal) needs exactly one thing from the harness:
`domain`. The engine shard later needs `store`, `registry`, `providers`,
`config`, `eventbus`. This change creates the kernel **as the shards
demand it, not ahead of them**: it copies into `zh/domain` only the types
the first shard's code references, and nothing from `store`/`registry`/
`providers` at all — those arrive in the engine proposal, when a shard
first imports them. This is the "copy only what's needed" rule applied
to the harness itself.

## What Changes

- `zh/domain` in the `zbot/zh` module: the tool contract (`Tool`, `Def`,
  `Result`, `Provider`, `Execute`, `Lookup`, `Multi`), the engine seam
  (`AgentEngine`, `ErrNoLiveRun`, `GoalRequest`, `TimelineEvent`), the
  event vocabulary the timeline carries, and the `MemoryStore` /
  `KnowledgeGraph` seams the memory shard will implement. Copied from
  `backend/zh/domain` **by reference**: a type enters only if the tools
  shard's copied code names it, or a later shard's seam requires it here.
- `zh/eventbus` (the session timeline bus, ~200 LOC) — the engine shard
  publishes to it; copied now because it is tiny and `domain`-only.
- **NOT in this change**: `store`, `registry`, `providers`, `config`,
  `noclobber`, `server`, `apigen`. Each lands with the proposal whose
  shard first imports it.

## Capabilities

### New Capabilities

- `zh-kernel`: the harness's pure contracts — stdlib-only, the one thing
  every shard may import.

## Impact

- **Code**: `zh/domain` (copied subset), `zh/eventbus`. Old tree untouched.
- **Boundaries**: `zh/domain` imports stdlib only (purity test); the
  hygiene ratchet's `deadcode` is 0 for what is copied — a type nothing
  references is not copied.
- **Risk**: low. The risk to guard is over-copying; AC3 exists to catch it.
