---
id: docs.architecture.design.repository-layout
title: Goal: the Karta repository layout
type: design
area: architecture
status: active
summary: The ratified repository layout — the five kinds of unit, what each may import and how the one tree replaced the donor.
tags: [architecture, boundaries, rules]
updated: 2026-12-14
---
# Goal: the Karta repository layout

Status: **reached** (2026-12-06, change 10 — the donor `backend/` was
deleted after both binaries passed the conformance suite). The checks in
`scripts/gates.sh` (rules 1.1, 5.x, 6.x) and `scripts/hygiene-gates.sh`
(rule 7) enforce the layout.

## The layout

```
karta/
├── zh/              ← module zbot/zh          — the harness (stdlib-only: compose, domain, eventbus, progress)
├── shards/          ← module zbot/shard/{engine,memory,tools} — capabilities (an engine is NOT one: it left shards/engine for engines/ in 18)
├── engines/         ← module zbot/engine/<name> — the engines: chess engines behind one protocol (the AgentEngine seam); only they import Eino (rule 6.6)
├── daemon/          ← module zbot/daemon      — the daemon: the contract's HTTP/SSE surface + the
│                                                        services it names + the headless main (rule 6.4)
├── agent-jk/        ← module zbot/agent-jk    — a product; composes the daemon with the embedded UI
├── desktop/         ← module zbot/desktop     — the window: a Wails v3 client that launches the product (rule 6.5)
├── contracts/       ← the daemon's OpenAPI contract
├── docs/  scripts/
└── Taskfile.yml     ← task verify runs the backend verification suite
```

Five kinds of unit (zh, shards, engines, daemon, the product — and the window as the product's client), six rules. **Where a package lives is decided by
what it imports**: zh is stdlib-only by constitution (no exceptions — not
even a "pure Go" sqlite; 04 exiled `textutil` for one `x/text` import, 05
the engine's kernel for fsnotify/keyring/x-sys/yaml/uuid/sqlite); a shard
imports zh and itself; an engine (18) imports zh + every shard + itself, and
only engines import Eino; the daemon and products are composers above all.
There is no `mcp-bridge` shard — MCP is a tools concern (03 put its
provider path in `shards/tools/mcp`; the probe lives with the daemon, its
only caller).

No `backend/`. No top-level `internal/`. No top-level `frontend/` — it retired into
`agent-jk/ui/` (09). The top level names exactly the things that exist.

## The six rules

The boundary rules (6.1–6.6), the one-module-per-unit rule and the hygiene ratchet (7) each live on their own file under [`architecture/rules`](../rules/) — the repository cites them by number, and [the rules index](../../rules-index.md) maps every citation to its file. What follows is the layout those rules guard.

## Why `backend/` goes — and when

`backend/` is history: the repo began as `frontend/` + `backend/`, and the
name described a two-part system. The Go tree is now three units; the
prefix says nothing they don't say better, costs a segment in every
import, and names a module ("backend") that `agent-jk` — a product with
an embedded UI — is not.

It goes **at slice 7**, bundled with the module split: the module path
(`zbot/backend`) changes there anyway, so the flatten is one churn, not
two, and `agent-jk/` is created in its final shape. Flattening earlier
would be a second 491-file import rewrite for a cosmetic gain.

## What each binary is

| Binary | Made of | Proves |
|---|---|---|
| `zbotd` (`zhd`) | zh + shards + the daemon's `main.go` | **built since 07** (`daemon/cmd/zbotd`): the daemon serves the contract headless — sessions, runs, the Timeline — no UI; it binds no `WardVault` and the ward routes are not mounted (the vault is `agent-jk`'s). `task test:conformance` drives this real binary through the generated client — the definition of "same behavior" |
| `agent-jk` | zh + every shard + the daemon + wards + embedded UI | **built since 08/09** (`agent-jk/main.go` — a ~12-line main over `daemon/boot` with the vault bound and the UI embedded via `-tags embedui`): with the vault bound every conformance scenario runs; the UI is served after the API routes |
| *(later)* any product | zh + any subset of shards | **any combination** — a ~40-line `main.go` |

`agent-jk/main.go`, the whole thing:

```go
// agent-jk/main.go — the whole thing (08, as delivered):
package main

import "zbot/daemon/boot"

func main() {
	boot.Main(boot.Config{Name: "agent-jk", Wards: openWards}) // the vault bound (wards_provider.go)
}
```

The recipe it calls (`daemon/boot`) composes every shard and the daemon
over the plate — `compose.Boot` was 01's name for what `mountAll` does —
and binds the ward seams iff a provider is given; the embedded UI (09)
joins as `Config.UI`.
Shards self-register (`init()` → `compose.Register`) for the in-process
path and are discovered from `~/.zbot/shards/` for the spawned-process
path (hard binding: add a binary, restart `zh`). The plate treats both
identically.

## Hygiene — the fourth thing the verifier checks

Rule 7, [on its own file](../rules/rule_15.md): a ratchet over dead code, over-budget files, suppressed warnings, markers and panics — every count only goes down, and a measurement that cannot run fails the gate rather than counting zero.

## Decisions closed (06)

- **Ward API endpoints** stay in the contract and are mounted by the
  daemon only when a `domain.WardVault` is bound (nil → the routes are
  absent, 404). The contract is never split; a product without wards
  does not advertise `/api/wards`. (`TestWardRoutesGatedByVault`.)
- **`intent` is in the engine shard** (05), not zh: it wraps the engine
  and zh is stdlib-only — the "part of zh" lean was never possible.
- **The HTTP surface is `daemon/`**, not `zh/server`: chi and
  oapi-codegen are third-party. It is a composer, not a shard (06).
- **`mcp-bridge` does not exist**; MCP is in `shards/tools` (03).
