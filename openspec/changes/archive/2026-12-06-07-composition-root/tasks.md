# Tasks

Done in `factory/07-composition-root`: 1.x f1bb8e8 · 2.x 2cb18d0 · 3.1 8808183 · 4.x d0a969e. Conformance against the NEW binary: 20/21 pass, the 2 ward scenarios skip with the recorded reason (the daemon binds no vault), `wards.unwired` added. Allowlist 17 → 3.

Copy whole (the root is a recipe, not a contract): per commit, `go build
&& go vet` green in the daemon and every shard and zh; the conformance
suite is the oracle.

## 1. The root

- [x] 1.1 Worktree; `daemon/cmd/zbotd/` from `backend/zh/cmd/zhd/*.go`
  (14 files); rewrite imports to zh / shards / daemon. Drop the donor's
  `mountMCP` (03's tools piece mounts MCP) and every `agent-jk/wards`
  reference (no vault: the daemon boots wards-less — Decision 1). Build.
- [x] 1.2 `shards/engine/registrypiece` — copied by reference from
  `backend/zh/registrypiece` (Provides "registry"; Needs nothing). Its
  tests copied; green in the shard.
- [x] 1.3 `task build:daemon` (`cd daemon && GOWORK=off go build
  -o bin/zbotd ./cmd/zbotd`; `bin/` ignored); the binary boots in a
  throwaway home (`--home`), bootstraps the storage rule's layout, serves
  `/healthz`.

## 2. The client and the suite

- [x] 2.1 `daemon/apiclient`: move the codegen config (`output:
  apiclient/gen.go`, `client: true`), copy `sse/` + tests; `task codegen`
  regenerates BOTH the daemon's and the donor's client (the donor still
  ships); the 5.3b hash covers both. Zero drift.
- [x] 2.2 `daemon/apiconformance` copied; its `go build ./zh/cmd/zhd`
  becomes `go build ./cmd/zbotd` from `daemon/`; `ZBOT_CONFORMANCE=1`
  `go test -race ./apiconformance/` green — all 21 scenarios against the
  NEW binary. Record any scenario the new tree cannot pass yet and why
  (none expected: everything the root names is in the new tree).
- [x] 2.3 Add the `wards.unwired` scenario: `GET /api/wards` → 404 on the
  new binary; the fixture's throwaway home holds `data/` and `config/`.
- [x] 2.4 `task test:conformance` re-pointed at the daemon (keep the
  donor's as `test:conformance:donor` until the donor retires); wired
  into `verify`.

## 3. The promise

- [x] 3.1 Workspace `deadcode` over the rebuilt tree: confirm the 10
  engine + 4 memory harness entry points are now reachable (they vanish
  from the report); shrink `newtree_allow` to the 3 `.Def` dispatch names;
  hygiene green; the deadcode row's baseline unchanged.

## 4. Docs and gates

- [x] 4.1 AGENTS.md: `daemon/cmd/zbotd` (the recipe — the 13 ordered
  engine setters, the memory distiller's lifecycle, what is NOT wired and
  why), `daemon/apiclient`, `daemon/apiconformance`, `registrypiece`;
  root map + Verification (build:daemon, test:conformance); goal doc's
  binaries row is now true — say so; README: 08 `agent-jk` is the last.
- [x] 4.2 Each AC verified to FAIL first, then pass; one-shot prints
  `ALL ACS MET`.
