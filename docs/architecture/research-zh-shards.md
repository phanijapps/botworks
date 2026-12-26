# Research: `zh` + `shards` — the path from today's tree to agent-jk

Status: research, not a plan. No code changed. Grounded in the tree at
`main` = `c280ad3` (2026-12-05), after `add-composition-runtime` archived.

## The target, in the user's words

```
backend/  -- Harness Core
  compose  [-- Entire compose Layer]

pieces/
  mcp-bridge -- [MCP Client Plugin] [All MCP Client code gets in here]
  eino       -- [Agent Engine Plugin]
  tools      -- [Core Tools]
  memory     -- [alaya plugin]
  ...

frontend/   -- UI for now

## Future (not today)
backend  --moves to-->  zh (zbot harness)  → Compose
pieces   --moves to-->  shards
frontend retired
agent-jk → composable [zh + shards] → APIs exposed → UI
```

Two distinct moves hide in that sketch, and they must not be conflated:

- **Near term — "a piece IS the capability."** Today a piece is a ~100-line
  lifecycle jacket sitting *beside* the real code. The target says the
  piece *contains* the real code.
- **Long term — extraction.** `zh` and each shard become independently
  versioned units composed by `agent-jk`. That is a packaging and API
  problem, and it is only tractable *after* the near-term move.

## Fact base (measured on the tree)

### 1. The jacket/capability split today (non-test LOC)

| Capability | Real code | Jacket | Total |
|---|---|---|---|
| mcp | `internal/mcpclient` 1,051 | `mcpbridgepiece` 107 | 1,158 |
| eino | `internal/engine/eino` 11,643 | `enginepiece` 98 | 11,741 |
| tools | `internal/tools` 584 + `wardtools` 1,601 + `chatplane.go` 98 | — | 2,283 |
| memory | `alaya/` 9,816 | `memorypiece` 106 + `embeddingpiece` 150 + `alaya_reader.go` 38 | 10,110 |

The plate is real and verified; the pieces are thin. "All the code gets in
here" means moving ~25k lines under `pieces/`. That is a relocation, not
a rewrite — but only if the boundaries below hold.

### 2. The dependency graph is a clean DAG (no cycles found)

```
domain ← eventbus, store, registry, config, providers, noclobber   (the kernel; imports nothing upward)

hooks, intent, mcpclient, synthesis  → registry
synthesis → providers, store
wardtools → tools
engine/eino → compaction, hooks, providers, registry, store, synthesis, tools, wardtools
```

The kernel is leaf-clean: `domain` imports nothing; `store → domain`;
`registry → domain, noclobber`; `providers → noclobber, config`. Every
capability depends only on the kernel or on a capability below it. This is
the single most important fact: **the tree is already layered for
extraction.** Nothing has to be untangled first.

### 3. Public surfaces a shard would carry

| Capability | Exported symbols |
|---|---|
| mcpclient | 33 |
| tools | 38 |
| synthesis | 29 |
| wardtools | 66 |
| intent | 104 |
| **engine/eino** | **453** |

The engine's surface is an order of magnitude larger than every other
capability's. It is the shard that will hurt.

### 4. Who reaches into engine internals today

Twelve non-test files import `internal/engine/eino`: the composition root
(8 files — recipes, by design), the three pieces that `Needs` it, and —
the one that matters — **`internal/server/engine_handlers.go`**, for a
single symbol: the `ErrNoLiveRun` sentinel. Everything else the server
touches goes through `domain.AgentEngine`. The server is already
engine-agnostic except for one error value; it is already alaya-free via
interfaces. `zh` can host the server without either shard.

## What this means

### The near-term move is a relocation with two hard edges

Moving code under `pieces/<name>/` is mechanical for mcp, tools, memory
(`alaya` is already a self-contained plugin-zone directory with its own
AGENTS.md and boundaries — it is the model for what a "piece that contains
its code" looks like). Two things are not mechanical:

1. **`engine/eino` → `pieces/eino`.** 453 exported symbols and 93 files
   importing `tools`. Relocating it is fine (Go import paths are the only
   cost); *sealing* it — so nothing outside reaches in except through
   `domain.AgentEngine` — requires first fixing the server's `ErrNoLiveRun`
   reach (move the sentinel to `domain`, one line) and then deciding what
   the plate's `Slots.Engine` publishes: the concrete `*einoengine.Adapter`
   today, or the `domain.AgentEngine` seam. The intent and recovery pieces
   call ~15 adapter methods that are *not* on the seam (SetMCPTools,
   ActiveWardName, EvictWard, DropSourceIndex…). Either those join the seam
   or the pieces keep importing the concrete type. That decision is the
   real design work of the near-term move.

2. **`tools`.** Three homes today (`tools`, `wardtools`, `chatplane.go`'s
   tool-plane wiring). `wardtools → tools` is a clean sub-dependency; they
   can be one piece with two packages. The chatplane wiring is a root
   recipe and stays in the root.

### The long-term move is a versioning problem, and the graph says it's solvable

`shards` only works if each shard depends on `zh` (the kernel + compose)
and never on another shard. Today that is already true of the package
graph: no capability imports another capability except `engine/eino`,
which imports `tools`/`wardtools`/`synthesis`/`compaction`/`hooks`. **The
engine is the one shard that depends on other shards.** Two options, to be
decided when extraction is real:

- **Engine as orchestrator-of-shards**: it declares its tool/compaction/
  hook needs as *slots* (`Needs`), and the pieces that own those code
  provide them. Then `pieces/eino` imports only `zh`. This is the plate's
  own model applied one level up — and it is the reason the plate exists.
- **Engine as a fat shard** that vendors the others. Simpler, but it makes
  the engine un-extractable and defeats the point.

The first is the path the architecture is already leaning down. The
`intent` package's `Wrapper` already wraps `domain.AgentEngine`; the
pieces already `Needs` slots. The remaining distance is: give the engine
slots for tools/compaction/hooks instead of imports.

### What `zh` is, concretely

Everything a shard may depend on: `domain`, `compose`, `eventbus`, `store`,
`registry`, `providers`, `config`, `noclobber`, plus the HTTP/SSE server
(`internal/server` + `apigen`) and the contract. That is a coherent,
engine-free, memory-free core — the graph proves it. `cmd/zbotd` becomes
`zh`'s composition root; `mount.go` is already its front door.

### `agent-jk`

"Composable [zh + shards], APIs exposed, UI" — a composition *product*
over the pieces: it picks shards, mounts them on the plate, exposes the
contract, and hosts a UI. Nothing in this research changes that; it just
confirms the pieces will be composable when the time comes, because the
kernel is clean and the engine's cross-shard dependencies can become slots.

## Recommended sequencing (when work starts — not now)

1. **Seal the engine's reach**: move `ErrNoLiveRun` to `domain`; decide the
   engine slot's type (adapter vs seam); extend `domain.AgentEngine` with
   the ~15 host methods the pieces use, or accept concrete-typed slots for
   the hub. Small, unblocks everything else.
2. **Relocate the easy three**: `mcpclient → pieces/mcp-bridge`,
   `tools`+`wardtools → pieces/tools`, `alaya` + its two pieces +
   `alaya_reader → pieces/memory`. Mechanical; the plate's tests prove
   nothing broke.
3. **Relocate the engine**: `engine/eino → pieces/eino`. Import-path churn
   only, once (1) is done.
4. **Promote `internal/compose` and the kernel to `zh`** — a module
   boundary (`go.mod`), not a directory move. The day the first shard
   leaves the repo is the day `zh` becomes a versioned module.
5. **Give the engine slots** for tools/compaction/hooks so `pieces/eino`
   imports only `zh`. *This is the step that makes `shards` real.*

Steps 1–3 are the "near term" and are each independently verifiable with
the existing suite. Steps 4–5 are the "future" and should not start until a
second consumer for a shard actually exists.

## Open questions (for the user, not blockers)

- Should `pieces/<name>` be hyphenated (`mcp-bridge`) or the Go package
  name (`mcpbridge`)? The sketch says hyphen; Go package names cannot be.
  Directory `mcp-bridge`, package `mcpbridge` — the convention `alaya`
  already follows in reverse (dir = package). Decide once.
- Is `intent` a shard or part of `zh`? It wraps the engine and is consumed
  by the server; it sits *between* kernel and engine. Today it imports only
  `registry`. Lean: part of `zh` (it is routing policy for goal runs), with
  the engine slot as its dependency.
- `frontend` retired — the contract (`contracts/openapi.yaml`) stays as the
  API surface `agent-jk` exposes; the Svelte SPA is what retires, not the
  contract. Confirm that reading.
