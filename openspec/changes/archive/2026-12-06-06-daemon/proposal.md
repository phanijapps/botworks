# Proposal

## Why

The daemon is the deliverable: the thing that serves `contracts/openapi.yaml`
(47 paths) over HTTP/SSE so a client can start a run, read a session, or
stream the Timeline. Until it exists in the new tree nothing can drive the
harness. It goes after the shards because it names nearly everything — and
this proposal settles three things the goal doc left open or got wrong,
each forced by evidence from 03–05.

## What Changes

- New top-level unit `daemon/` (module `zbot/daemon`): the contract's
  handlers (chi + oapi-codegen, copied from `backend/zh/server`, 12.7k
  LOC), the generated `apigen` (regenerated in place by `task codegen`),
  the harness services its handlers name — `chat` (833), `skillhub`
  (1.1k), `mcpimport` (540), `scheduler` (289), `uiprefs` (274) — and the
  MCP probe (287). ~18k LOC.

  > *Amended 2026-12-05 (during 1.1):* this first said "and the headless
  > `main.go`" while ALSO deferring "the composition root" to the next
  > change — a contradiction. The headless main IS the composition root
  > (`backend/zh/cmd/zhd`: ~10 files, the 13 ordered engine setters, the
  > memory distiller wiring, the point where every shard converges and
  > where the 14 allowlisted harness entry points become live). It moves
  > to 07 with `apiconformance`, which needs the real binary. 06 delivers
  > the daemon as a LIBRARY — server, services, probe, deletion
  > coordinator — proven by its own suite and mountable by any root.

### Decision 1 — the daemon is a third kind of unit, above zh and shards

The goal doc places the HTTP surface in `zh/server`. That is impossible
under the constitution as applied in 04 and 05: the server imports
`github.com/go-chi/chi/v5` and `github.com/oapi-codegen/runtime`, and zh
is stdlib-only — the rule that exiled `textutil` (04) and the kernel (05).
Nor is it a shard: it sits at the TOP of the dependency graph — it names
the kernel concretely (`store` ×22, `providers` ×14, `registry` ×9) and the
engine concretely (`eino`, `intent`), and a shard may import neither
(rule 6.2). Forcing it into a shard would mean carving every kernel method
the handlers call into `zh/domain` interfaces — contracts defined by
whatever HTTP handlers happen to call, and still the concrete engine in two
places. The donor already had the right shape: `backend/zh/server` +
`backend/zh/cmd/zhd` were the daemon tree ABOVE the core. It only needs a
home above `zh/` and `shards/`.

**New rule 6.4:** *`daemon/` imports `zh/` and `shards/`; nothing imports
`daemon/` except a product's main.* (Mirrors 6.3.) The daemon is a
COMPOSER, like a product, minus the product: no UI, no wards of its own.

### Decision 2 — `mcp-bridge` is retired; MCP is part of tools

The goal doc lists a fourth shard, `mcp-bridge`. The donor's
`backend/shards/mcp-bridge` is 1,149 LOC, and 03 already copied its
provider path into `shards/tools/mcp` (mounted by the tools piece). What
remains is a redundant second compose piece (deleted by omission) and the
**probe** (`GoSDKProber`: "test this MCP server config"), whose only caller
is the server — copied with the daemon here, as its caller arrives.

### Decision 3 — ward routes stay in the contract, mounted only when a vault is bound

The goal doc's open "slice-7 contract split": do the ward routes
(`/api/wards`, `/api/wards/{name}`, `/api/wards/{name}/warden`,
`/api/sessions/{id}/leave-ward` — 4 of 47 paths) stay in the contract or
move to the product, so a product without wards does not advertise them?
Both, without splitting the contract: the routes stay in
`contracts/openapi.yaml` (the daemon's full surface) and the daemon mounts
them **only when a `domain.WardVault` is bound**. Nil vault → the chi tree
has no `/api/wards` route → 404; bound → mounted. That is the
any-combination guarantee applied to the API. The ward seam grows by
exactly what the ward handlers call (`Index`, `Detail`, `Root`).

> *Amended 2026-12-05 (reviewer P1) — the deletion design as DELIVERED,
> not as first written.* Decision 3 first said the API's ward deletion
> "becomes a `WardVault` method the product implements; the daemon never
> touches the vault's files." That is neither what the constitution says
> nor what was built: rule 1 gives the daemon ONE vault write — explicit
> user-confirmed ward deletion — as a two-phase commit that must hold the
> session store AND the vault directory together (`warddelete.Coordinator`:
> stage the directory, `BeginWardDeletion`, commit). That coordinator is
> the daemon's, so `WardVault.Root()` is exposed for exactly two named
> callers — the coordinator and the roster's `vault_root` field — and
> nothing else may build a path from it (the engine never does). The
> handlers' own nil-vault 503 branches stay as defence in depth but are
> unreachable through the router; the contract's three ward 503s are
> updated to 404 in this change (see Impact).

### The zhd row, corrected

The goal doc says `zhd` is "zh alone — sessions, runs". Sessions need
`store`, which lives in the engine shard since 05; "zh alone" was never
possible as written. Corrected: **`zbotd`/`zhd` is the daemon unit's
binary** — zh + shards + the daemon's `main.go`, headless (serves the
contract, no UI). `apiconformance` ("the REAL zbotd, built fresh") finally
has a target. `agent-jk` composes the daemon's server with the embedded UI.

### NOT in this change

`apiclient` (21k generated client — belongs to the clients, i.e. the
product) and `apiconformance` (it drives a real daemon binary — the next
change, with the composition root). `agent-jk`. Deleting the donor.

## Impact

- New: `daemon/` (`zbot/daemon`), its `go.work` entry, AGENTS.md per
  package, a rule-6.4 gate row.
- **`zh/` changes in `zh/domain/` alone, by what the daemon names** —
  `ward_api.go`, `mcp_probe.go`, `WardVault.Index/Detail/Root`,
  `NormalizeSessionType`'s home; no interfaces carved for the kernel; four
  packages, stdlib-only. `shards/` changes only in `wardtest` (the
  reference host grows `Index`/`Detail`/a two-rule lint).
- `contracts/openapi.yaml` changes in exactly three places
  (CONTRACT_CHANGE=1): the ward operations' `503 "not wired"` becomes
  `404 "no vault bound, route not mounted"` — the gate made the 503
  unreachable, and a contract documenting an unreachable status is drift.
  All three generated clients regenerate (the donor's Go client and the
  frontend's TS schema change mechanically, 45 + 30 lines; the daemon's
  server glue has no response structs and does not change). `task codegen`
  writes `daemon/server/apigen/gen.go`.
- Docs: `docs/architecture/goal-repository-layout.md` (server → daemon;
  `mcp-bridge` retired; zhd row; intent is in the engine shard), root
  `AGENTS.md` (Repository Map, the three-kinds table gains a row),
  go-rules 6.4.
- Risk: high — the largest single copy yet; the ward seam growth must stay
  a product concern behind `domain.WardVault`.
