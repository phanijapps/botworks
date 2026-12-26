# Tasks

Done in `factory/08-agent-jk`: 1.x cf3da4f · 2.x–4.3 a2d9095 · 5.x (the docs commit). Conformance: product 21 pass / 1 skip, daemon 20 / 2 — the three ward scenarios invert exactly. Allowlist floor: ONE name (readFileTool.Def), not the predicted two. `Config.Wards` became a factory (the vault root is a config key the recipe loads). Three dead ward names deleted.

Copy, then ADAPT (the seam's types replace the product's own). Per commit:
build + vet green in agent-jk, the daemon, every shard and zh; the two
conformance runs are the oracles.

## 1. The recipe becomes a library

- [x] 1.1 Worktree. Move `daemon/cmd/zbotd/*.go` (the recipe) into
  `daemon/boot` as package `boot`: `Run(ctx, Config{Home, Wards
  domain.WardProvider, UI fs.FS})`; flag parsing stays in a `Main(Config)`
  the two mains call. `cmd/zbotd/main.go` → a thin call with no provider.
  The daemon's suite + `wards.unwired` unchanged-green; `task
  build:daemon` unchanged.
- [x] 1.2 Behind `cfg.Wards != nil`: the engine's `SetWardProvider`, the
  server's vault (`server.New(..., cfg.Wards.Vault(), ...)`), the intent
  wrapper's ward index, `wireSessionModel(..., wardsBound=true)` and the
  restart recovery it gates, session eviction's vault, the chat plane's
  ward host + guarded ward tools (`NewWardGuard`), and
  `warddelete.Coordinator.Recover` at startup — all as the donor's root
  had them, through the seam. Nil provider = exactly 07's behaviour.

## 2. The vault

- [x] 2.1 `agent-jk/go.mod` (`zbot/agent-jk`; replaces for zh, shards,
  daemon, the memory driver), `go.work` entry, the third_party symlink.
- [x] 2.2 `agent-jk/wards` from `backend/agent-jk/wards` whole; delete
  its `WardInfo/WardDetail/Node/Finding` in favour of `zh/domain`'s;
  adapt `Index`/`Detail` to the domain types; add `LocalOnlyWard(name)`,
  `OrchestratorModel(name)` over the existing dir-based reads; `Root()`
  already. `var _ domain.WardVault = (*Vault)(nil)` (the PROVIDER is a small type in the
  main package — `Vault.NewHost` would import the host package, which imports
  the vault; *amended 2026-12-05*). Tests copied;
  the resolver's reject-inside-~/.zbot test among them.

## 3. The host and tools

- [x] 3.1 `agent-jk/wardtools` from `backend/shards/tools/wardtools`
  whole; 9 signatures to the seam's `WardView`/`WardTransition`; add
  `Tools()` (the `domain.WardTools` plane over its constructors),
  `ActiveSection()` (= `Packet(view)`), `Exists(rel)`, `LocalOnlyWard`,
  `LocalOnlyTemplate`. `var _ domain.WardHost = (*Host)(nil)`. Tests
  copied; the engine's ward tests (`wardtest`-bound) are the behaviour
  oracle for the host — add one test binding the PRODUCT host into the
  engine where `wardtest` stood — delivered as `seam_test.go`: the plane from `host.Tools()` executed against a real vault (the test that caught the nil-vault P0), and the guarded plane the chat recipe composes.

## 4. The product main, the suite, the promise

- [x] 4.1 `agent-jk/main.go`: `boot.Main(boot.Config{Wards: provider})`
  (bootstrap + open the vault as the donor's root did). `task
  build:agent-jk`. Boots in a throwaway home; `GET /api/wards` 200.
- [x] 4.2 `apiconformance`: `ZBOT_CONFORMANCE_TARGET=product` builds
  `agent-jk` (`go build -o … .` from `agent-jk/`, GOWORK=off) and drives
  it; `task test:conformance:product`. All 22 scenarios: the 2 vault ones
  PASS, `wards.unwired` SKIPs. The default target unchanged.
- [x] 4.3 Allowlist 3 → 2 (`NewWardGuard` reachable); deadcode over all
  four trees = the two `.Def` names. Rule 6.3 gate row (nothing below
  imports `zbot/agent-jk`), plant-falsified. Hygiene rows measure
  `agent-jk/`.

## 5. Docs, acceptance

- [x] 5.1 AGENTS.md: `agent-jk/` (the product: what it owns, the seam it
  implements, how both binaries run), `daemon/boot` (the recipe as a
  library; the two thin mains); root map + Verification (build:agent-jk,
  test:conformance:product, the 6.3 gate); goal doc's agent-jk row;
  README (09 = the clients).
- [x] 5.2 Each AC verified to FAIL first, then pass; one-shot prints
  `ALL ACS MET`.
