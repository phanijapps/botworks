# Tasks

> All delivered (03). Reconciled 2026-12-05 before archiving: the boxes were never ticked; the work landed — `shards/tools` is module `zbot/shard/tools`, `piece.go` the Piece publishing the composite on "tools".

Copy by reference from the donor (`backend/shards/tools/core`,
`backend/zh/skillhub` skill-loading half, `backend/shards/mcp-bridge/
mcpclient`): a function enters only if the provider being built calls
it. `wardtools` is NOT copied (product concern → agent-jk). Per commit:
`go build ./... && go test -race ./...` green in the shard; the boundary
test green.

## 1. The module and the core provider

- [x] 1.1 `shards/tools/go.mod` (module `zbot/shard/tools`), `core/`
  with `AGENTS.md`, the built-in tools, and a `boundary_test.go` that
  asserts the dependency closure contains only `zbot/zh/…` and
  `zbot/shard/tools/…`. Add to `go.work`.
- [x] 1.2 `piece.go`: the `Piece` (Name "tools", Needs nothing, On builds
  the provider, publishes on the `"tools"` slot, undo = withdraw). Tests:
  mounts, publishes, a consumer piece reads `.Tools()` through
  `view.Value` with no import of the shard; unmount runs once.

## 2. Skills and MCP as sub-providers

- [x] 2.1 `skills/`: **NOT copied — the premise was wrong, and the
  measurement says so.** There is no skill *loader*. `zh/skillhub` is the
  skills MARKETPLACE — an HTTP index client, an archive/repo staging
  store — a server concern this change excludes, consumed only by
  `main.go` and `skillhub_handlers.go`. Skills reach the model through
  the ENGINE: prompt injection (`{{.Skills}}` in the intent analyzer; the
  registry's `Skills` in `contextbudget.go`) and the `karta_skill` tool
  the engine itself defines (`shards/engine/eino/contextbudget.go:62`).
  Both belong to 05, where their code and the registry they read live.
  Copying a "skill provider" here would have been a copy made to match
  the proposal's wording rather than the donor's shape.
- [x] 2.2 `mcp/`: the MCP `Executor` as a tool provider (stdio servers,
  `Close` killing children — copied with its `/proc`-observing test).
  Copied by reference (executor, close, resolve, live-identity — NOT the
  probe path). `WithCapabilities` narrowed from `registry.Snapshot` to
  `map[string]domain.MCPSpec`, so the package never imports a registry.
  **Restructured after review (P1-3):** the executor is built by
  `NewExecutor` and composed BY the tools piece, which owns the
  `"registry"` need — a sub-piece could never hand its result to the
  composing piece reactively. No registry mounted = an empty manifest
  map = builtins only (the spec's scenario). Tests: child process gone
  after Close; empty manifests yield no tools; executor satisfies
  `domain.Provider`.

## 3. Seal

- [x] 3.1 Boundary gate for this shard turns **enforcing** in
  `scripts/backend-gates.sh` (6.2 for `shards/tools`, via
  `ENFORCED_SHARDS`). `deadcode -test` → 0. `zbot-reviewer` read-only.

  **Review findings — all fixed:**
  - **P1-1** the shard's `go.mod` had no `require` for the MCP SDK — it
    built only because `go.work` resolved it from the backend module;
    `GOWORK=off go build` failed. Fixed (`go mod tidy`; own `go.sum`).
    Chasing it exposed that the enforced gate block **had never run** (a
    `cd` re-derived the repo root from `$0` after the script's top had
    already `cd`'d into `backend/`; `set -e` killed it), and that when it
    did run it failed open (`go list` doesn't verify `go.sum`). Rewritten
    with `REPO_ROOT` captured once and `go build` as the standalone
    check; falsified by three plants (missing go.sum; unresolvable
    import; a module that builds standalone yet imports the donor —
    the closure check names `zbot/backend/zh/domain`).
  - **P1-2** `TestBoundary` covered only `core/`. Moved to the module
    root; runs `GOWORK=off` over `./...`; a `go list` failure is a failure.
  - **P1-3** MCP could never reach the slot: a sub-piece's `Out` callback
    fires after the composing piece read `SubProviders` once. Fixed by
    design: the tools piece owns the registry need and builds the
    executor in `On`; `Out` is gone.
  - **P1-4** AC4 unmet — the consumer named `tools.Slot`. `Slot` alias
    removed; the consumer lives in `consumer_test.go` with zero shard
    imports; AC4 checks imports, not prose.
  - **P2-2** compose's `Name`/`LivePieces` exports became speculative
    after the rewrite — removed. **P2-6** `task verify` never ran the new
    tree: `test:zh` and `test:shards` added (standalone, `GOWORK=off`).
  **P2-7** `/proc` test skips without `/proc`. **P2-5** stale copied
  comments fixed. P2-1/3/4/8 superseded by the P1 fixes.
