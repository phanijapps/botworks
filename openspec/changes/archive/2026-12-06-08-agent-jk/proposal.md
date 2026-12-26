# Proposal

## Why

Everything the harness can do is in the new tree except the one thing that
makes it Karta: wards. The engine's `"wards"` slot is unbound, the
daemon's ward routes are not mounted, two conformance scenarios skip, and
`modelrouting.NewWardGuard` sits in the deadcode allowlist on the promise
that "a product with a vault wires it." This change is the product — the
vault, the ward host and tools, the `main` that binds them — and the
proof that the seam built in 05/06/07 is complete: with the vault bound,
every scenario runs.

## What Changes

- **`daemon/boot`** — the composition recipe (07's `cmd/zbotd`, ~2.7k
  LOC) becomes a LIBRARY: `boot.Run(ctx, boot.Config{Home, Wards
  domain.WardProvider, UI fs.FS})`. `daemon/cmd/zbotd/main.go` shrinks to
  a call with `Wards: nil`. The ward wiring 07 dropped by decision returns
  behind `if cfg.Wards != nil`: the engine's `SetWardProvider`, the
  server's vault (the routes mount), the chat plane's ward host and tools
  (`NewWardGuard` becomes reachable), restart recovery, session eviction,
  and `warddelete.Coordinator.Recover` at startup. This is the goal doc's
  promise made literal: *any product = zh + any subset of shards + a
  ~40-line `main.go`*.
- **`agent-jk/`** (module `zbot/agent-jk`, rule 6.3 — nothing imports it):
  - `wards/` — the vault (`backend/agent-jk/wards`, 1.1k LOC: bootstrap,
    conf + lint, `TouchLastUsed`, v2 migration, roster/detail) ADAPTED to
    the seam: `*wards.Vault` implements `domain.WardVault` + the
    provider. The product's own `WardInfo/WardDetail/Node/Finding` copies
    are deleted in favour of `zh/domain`'s (06 copied them FROM here).
  - `wardtools/` — the per-session host and the file/shell tools
    (`backend/shards/tools/wardtools`, 1.6k LOC) ADAPTED to
    `domain.WardHost`: 9 signatures moved to the seam's view/transition
    types, 5 seam methods added over logic the host already has
    (`Tools`, `ActiveSection`, `Exists`, `LocalOnlyWard`,
    `LocalOnlyTemplate`). The source guards (`SourceIdentity`,
    `With*`) are the donor's — the reference host (`wardtest`) was
    modelled on them.
  - `main.go` — `boot.Run` with the vault bound. (The embedded UI is 09.)
- **The suite**: `task test:conformance:product` drives the PRODUCT
  binary; the two vault scenarios run and pass, `wards.unwired` skips with
  the recorded reason. The daemon's own suite (07) stays green with the
  inverse — the any-combination guarantee proven at the binary level, both
  ways.
- **The allowlist**: 3 → 2 (`NewWardGuard` reachable). Deadcode over all
  four trees reports exactly the two `.Def` dispatch names.

### Decision — the recipe is a library; the product is a thin main

07's `cmd/zbotd` is the donor's recipe copied whole. Rather than fork it
into a second wards-ful copy, it moves under `daemon/boot` and both mains
call it — one recipe, two products (`zbotd` headless and wards-less;
`agent-jk` with wards, and with the UI from 09). Rule 6.4 holds: a
product's `main` may import the daemon; nothing below it may.

### Decision — the clients are 09

The terminal client (`backend/cmd/zbot`, 2.4k LOC, Bubbletea/cobra) and
the Svelte SPA (`frontend/`, 69 files → `agent-jk/ui/`, embedded) are the
product's CLIENTS — separate codebases with their own toolchains (Go;
pnpm/Svelte) and the embed. They follow as **09** once the product core
is proven here. Not boiling the ocean: 08 is the seam's completion, 09 is
its two faces.

### NOT in this change

The CLI and the UI (09). The Wails shell (never landed). Deleting the
donor — now measurable: when the product binary has passed the full suite
for a release cycle.

## Impact

- New: `daemon/boot`; `agent-jk/{main.go, wards/, wardtools/}` + its
  `go.work` entry; rule 6.3 enforced in the gate (nothing imports
  `zbot/agent-jk`); `task build:agent-jk`, `task test:conformance:product`.
- `daemon/cmd/zbotd/main.go` → a thin call (behaviour unchanged: its own
  suite and `wards.unwired` stay green).
- `zh/` unchanged. `shards/` unchanged except the allowlist.
- Docs: the goal doc's `agent-jk` row; root `AGENTS.md` (the product, how
  to run both binaries); README (09 is the last).
- Risk: high — the seam's first real implementation; the adaptation is
  mechanical but the guards (`SourceIdentity`, `With*`) are the security
  boundary the engine's re-authorization depends on.
