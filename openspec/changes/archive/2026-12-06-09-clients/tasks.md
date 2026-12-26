# Tasks

Done in `factory/09-clients`: 1.1 b18cc75 · 2.x b140437 · 3.x/4.1 3eb68d3 · the rest (embed fix, one-shot) in the fix commit. Measured: the embed keeps its `ui/dist` prefix (a named-field FS strips it — an EMBEDDED embed.FS leaked the raw root past ReadFile/Stat and served nothing); the daemon resolves the vendored LadybugDB extensions at runtime via `go list -m` from its cwd, so the boot probes run it as the fixture does (cwd daemon/, workspace on).

Two moves and one handler. Per commit: the Go units green; the SPA's
own gates (`task check:frontend`) are the UI oracle, the conformance
suite the API's.

## 1. The UI moves

- [x] 1.1 Worktree. `git mv frontend agent-jk/ui`; `.gitignore` covers
  `agent-jk/ui/{node_modules,dist,test-results}`; `pnpm install` at the
  new path; `task check:frontend` re-pointed (0 errors + build);
  `task build:ui`. `task codegen`'s TS output → the new path; the rule
  5.3b hashes → the new paths. Zero drift.

## 2. The product serves it

- [x] 2.1 `daemon/server`: `MountUI(fsys fs.FS)` — a static handler
  (`http.FileServerFS` over the sub `dist`), `/assets/*` immutable,
  `index.html` no-cache, SPA fallback for non-`/api` misses; mounted
  AFTER the API routes (API precedence). Tests: `/`, an asset, a client
  route, `/api/nope` → JSON 404, no-UI → 404.
- [x] 2.2 `boot.Config.UI` → `daemonSrv.MountUI(prod.UI)` when set.
- [x] 2.3 `agent-jk/ui_embed.go` (`//go:build embedui`, `//go:embed
  all:ui/dist`) + `ui_none.go` (`//go:build !embedui`); `main.go` passes
  `UI: embeddedUI()`. `task build:agent-jk` = `build:ui` then
  `go build -tags embedui`. The conformance product target stays
  untagged. A boot test (both halves) — the daemon started in a
  throwaway home (real HOME for ~/.lbdb; `wards.vault_root` → temp),
  curl `/`, `/assets/<js>`, `/sessions/x`, `/api/sessions`,
  `/api/nope`.

## 3. The CLI moves

- [x] 3.1 `git mv backend/cmd/zbot agent-jk/cmd/zbot`; imports →
  `zbot/daemon/apiclient(/sse)`, `zbot/daemon/apiconformance`; go.mod
  gains the CLI's third-party (bubbletea, cobra, lipgloss);
  `task build:cli` → `agent-jk/bin/zbot`; `go vet` + tests green,
  `ZBOT_CONFORMANCE=1 go test ./cmd/zbot/...` green (the fixture builds
  the daemon from its own module — unaffected by the caller).

## 4. Gates, docs, acceptance

- [x] 4.1 `verify`: `check:frontend`, `build:ui`, `build:cli` (and the
  tagged `build:agent-jk`). Rule 6.3 still holds for the whole product
  incl. the CLI. AC3's contract-only check added to the gate (a CLI
  import of a shard or the server fails it), plant-falsified.
- [x] 4.2 Docs: root `AGENTS.md` (the product's two faces; how to build
  and run both binaries with the UI; Verification), `README.md`, the goal
  doc's `agent-jk` row whole; `agent-jk/AGENTS.md` (+ `ui/`, `cmd/zbot/`
  notes); the sequencing README — 09 done, the donor's retirement next.
- [x] 4.3 Each AC verified to FAIL first, then pass; one-shot prints
  `ALL ACS MET`.
