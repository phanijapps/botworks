# Tasks

Done in `factory/06-daemon`: 0.1 e870c67 · 1.x aab512b · 2.x 0a3c51c · 3.1 82d2724 · 4.1 aab512b · 5.x c44df70 · 6.1 c44df70; the review round (contract 503→404, drift gate, docs) in the fix commit. Task 1.3's `github.com/a/b.git` was a fake URL in test data, not an import.

Copy by reference. Per commit: `go build && go test -race` green in the
daemon and in every shard and zh. The server's own suite (33 test files,
2.6s) is the behavior oracle; the apiconformance suite (a real daemon
binary) arrives with the composition root, not here.

## 0. Ratify the map (docs only — before any code)

- [x] 0.1 `docs/architecture/goal-repository-layout.md`: add `daemon/` as
  the third kind of unit (above zh and shards; rule 6.4); strike
  `zh/server` and `mcp-bridge`; fix the zhd row (zh + shards + the
  daemon's main, headless); close "Decisions still open" — ward routes
  gated by the bound vault, intent is in the engine shard. Root
  `AGENTS.md`: Repository Map + the three-kinds table gains the daemon
  row; `docs/development/go-rules.md` gains rule 6.4 with its gate.

## 1. The module and the copy

- [x] 1.1 `daemon/go.mod` (`zbot/daemon`; `replace zbot/zh => ../zh`,
  `replace zbot/shard/engine => ../shards/engine`, … as the imports
  demand), `go.work` entry, the `backend/third_party` symlink in the
  worktree. Build an empty module; commit the skeleton.
- [x] 1.2 Copy `backend/zh/server` → `daemon/server` (handlers, the 33
  test files, `apigen/`) whole; rewrite imports:
  `zbot/backend/zh/{domain,eventbus,compose}` → `zbot/zh/…`;
  `zbot/backend/shards/engine/*` → `zbot/shard/engine/*`;
  `zbot/backend/zh/{store,providers,registry,config}` →
  `zbot/shard/engine/*`; `zbot/backend/zh/server/apigen` →
  `zbot/daemon/server/apigen`. Build; `go mod tidy`.
- [x] 1.3 The services the handlers name, copied whole as their callers
  appear: `chat`, `scheduler`, `skillhub`, `mcpimport`, `uiprefs` →
  `daemon/<name>/`, each with an `AGENTS.md`. Resolve `skillhub`'s
  `github.com/a/b.git` import BEFORE copying (placeholder or real —
  record which).
- [x] 1.4 Wards: the `agent-jk/wards` imports become `domain.WardVault`,
  grown by exactly what the ward handlers call: `Index`, `Detail`, `Root`
  (the last for the daemon's two-phase deletion coordinator — rule 1's one
  sanctioned vault write — and the roster's vault_root). The daemon's
  tests bind the reference provider
  from `zbot/shard/engine/wardtest` (a composer may import a shard).

## 2. The ward gate

- [x] 2.1 The server's router: the ward routes are registered into the
  chi tree only when the `WardVault` is non-nil. Route mounting is a pure
  function of (router, vault).
- [x] 2.2 `TestWardRoutesGatedByVault`: nil → `GET /api/wards` 404 and
  `chi.Walk` finds no `/api/wards` pattern; bound → 200 with the roster.
  Plant-falsify both directions.

## 3. Contract-first holds

- [x] 3.1 `task codegen`: the server apigen config moves to
  `daemon/server/apigen/oapi-codegen.yaml` with `output:
  server/apigen/gen.go` (relative to `daemon/`); regenerate; zero drift
  on a second run; `contracts/openapi.yaml` byte-identical to `main`.

## 4. The MCP probe arrives with its caller

- [x] 4.1 Copy `backend/shards/mcp-bridge/mcpclient/mcpclient.go`'s probe
  path (`GoSDKProber` and helpers) into `daemon/server` beside the MCP
  handlers; the redundant `piece/` is NOT copied. `shards/` has no
  `mcp-bridge`; the probe's suite (copied) is green.

## 5. Gates, lint, docs

- [x] 5.1 Rule 6.4 gate in `scripts/backend-gates.sh`: (a) no package in
  `zh/` or `shards/` reaches `zbot/daemon`; (b) the daemon's closure has
  no `zbot/backend` or `zbot/agent-jk` path. Plant-falsify both.
- [x] 5.2 `lint:daemon` task (the backend's config, standalone); hygiene
  rows cover `daemon/` (the ratchet's `gofiles`/greps include it); lint
  clean; a plant fails each extended row.
- [x] 5.3 AGENTS.md: `daemon/AGENTS.md` (what it is, the three decisions
  it embodies, the vault gate, how it reaches the kernel), one per
  package; root map + Verification updated.

## 6. Acceptance

- [x] 6.1 Each AC verified to FAIL first, then pass; one-shot prints
  `ALL ACS MET`.
