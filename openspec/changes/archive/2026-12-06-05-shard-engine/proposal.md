# Proposal

## Why

The engine is the shard that drags a third of the harness with it and
the one that, in the old tree, imported four other shards. It goes last
so that every seam it needs already exists as a slot. This proposal is
where the engine's cross-shard imports are resolved **by copying less**:
tools come from the `"tools"` slot, memory from `"memory"`, hooks and
compaction are copied *into the shard* (they are the engine's policy),
and the kernel grows by exactly what the engine's copied code imports.

## What Changes

- New module `zbot/shard/engine` at `shards/engine/`: `eino` (the
  adapter), `compaction`, `hooks` (the runner), `intent`, `synthesis`,
  `modelrouting`, `resourceindex`, `sysprompt` — the engine and the
  policy it runs, one shard. Copied from `backend/shards/engine`.
- Three pieces: **engine** (Needs `"tools"` + `"memory"`; configures the
  adapter through a root recipe), **intent** (wraps the engine; Needs
  engine + memory + a `"registry"` slot), **recovery** (Needs engine +
  memory + registry; its Off is `synthesis.Service.Shutdown`).
- The kernel grows **because the engine imports it**: `zh/{store,
  registry, providers, config, progress}` are copied in with only the
  symbols the engine's copied code names. `wards` is **not** copied —
  the engine takes a `"wards"` slot (`domain.WardHost` interface); a
  product without wards leaves it unbound and the ward tool plane
  never mounts.
- **NOT in this change**: the HTTP server / contract (a later harness
  proposal), `agent-jk`.

## Capabilities

### New Capabilities

- `shard-engine`: the agent engine as a shard — consuming tools, memory
  and registry through slots, owning its policy, importing only `zh`.

## Impact

- **Code**: `shards/engine/` (~14,000 LOC copied from ~15,500 — the
  ward coupling and dead code stay behind). `zh/` grows by the kernel
  the engine names (~9,000 of the donor's 16,700).
- **Boundaries**: 6.2 enforced for `shards/engine` — the first shard
  with cross-shard needs met entirely by slots.
- **Risk**: high. 11,600 lines of adapter, the intent/recovery recipes,
  and the ward decoupling. Mitigated by the donor's engine suite (the
  15s one) running unchanged against the copied code.
