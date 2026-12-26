> 07: drives the NEW binary. `DaemonDir()` is `daemon/`; the suite builds
> `./cmd/zbotd` fresh (`GOWORK=off` — the module's replaces must resolve)
> and starts it there. 08: `ZBOT_CONFORMANCE_TARGET=product` builds `agent-jk`
> (the vault bound) instead — `task test:conformance:product`; the two
> runs are inverses on the three ward scenarios. 30: one product (einohand;
> `product-hand` is the old name and maps to `product`) — `task
> test:conformance:product` builds the `karta` client beside it; `research.one-schema-run` (a
> `DaemonOnly` scenario with no client half in the manifest, like
> `wards.unwired`) drives a goal run against a scripted loopback model and
> `research.mcp-url-server` (41, `DaemonOnly` too) starts a streamable
> HTTP MCP server in the test, adds it through `POST /api/mcps` as a URL
> server, and drives a research run whose scripted model lists its tools
> and calls one over `karta mcp call` — the tool row carries the answer;
> `research.delegated-review` (40a, `DaemonOnly` too) one that delegates:
> `karta delegate run` starts a child execution of the same session, `wait`
> folds its answer back, the state surface holds the child execution under
> the root's, and the events stream replays the two delegation events; the original text continues:
> asserts the product offered exactly one tool definition; 24:
> `chat.one-schema-run` proves the same on a Quick Chat exchange; 20:
> `research.shell-by-default` runs a plain command, `karta ward list` and a
> script calling `karta` through the real client, bridge and engine;
> `chat.shell-by-default` runs a plain command in Quick Chat (the chat's run
> directory, no bridge). Scenarios declare capabilities: `NeedsVault` /
> `NeedsNoVault`; `RunAll` probes `GET /api/wards` once and knows THREE
> states — 404 wards-less, 200 vaulted, anything else a BROKEN gate (a
> failure, never a skip). `wards.unwired` proves the wards-less daemon.

# apiconformance

The client conformance suite — the definition of "same behavior" across
clients (cli-foundation D-L2/D-L3): the REAL `zbotd`, built fresh and
started in a throwaway home, driven through the generated client
(`daemon/apiclient` + its `sse` decoder) by one scenario per id in
`contracts/conformance-scenarios.json`. Test infrastructure, like
`shards/engine/seams/contracttest` — but its fixture and driver are NON-test
files, so the donor's CLI tests (until the CLI moves to the product, 09) run the same scenarios through the same
transport (`RunAll`).

- Boundaries: it NEVER imports `daemon/server` or the config package — a
  client sees a process, not a function; the daemon's config ships as
  `testdata/config.yaml` (placeholders replaced). It runs only with
  `ZBOT_CONFORMANCE=1` (`task test:conformance` / `:product`, inside `task verify`),
  decided by `optIn()` in `TestMain` and in the suite's two tests (30: not
  opted in, they skip and the package's plain unit tests still run), so a
  plain `go test ./...` never pays for the build. `runner.go` holds the
  `Scenario` type and `RunAll`: a `ProductOnly` scenario (the one-engine
  runs — the `karta` client beside the product, the bound vault) skips
  on the daemon target with the reason.
  Rule 5.5b (the CLI's contract-only closure) would flag a build-by-path
  through the product: build via the relative `./cmd/zbotd` (`daemon.go`). Non-test code takes `ctx` from the caller (rule 2.2).
- The fixture recipe (`daemon.go`, measured — design D-L2): build with
  cgo into a temp dir; `<home>/config.yaml` with
  `server.address` + `wards.vault_root`; a fake `HOME` seeded with a copy
  of the operator's `~/.lbdb` (the embedded core's official `fts`
  extension — `task setup:alaya`; skipped with a message when absent),
  `ZBOT_HOME` and `XDG_CACHE_HOME` temp; cwd = `daemon/` (07) (the vendored
  preload walks relative to it); `/healthz` ≈0.7 s; stop = cancel streams
  → SIGTERM → wait → SIGKILL (exit 1 accepted only with a stream open).
- Entrypoints: `StartDaemon(ctx, tb)` / `Daemon.Stop(ctx)`, the exported
  helpers for `cmd/zbot`'s lifecycle tests — `BuildDaemon(ctx, tb)` (the
  cgo build), `SeedFakeHome(ctx, tb, dir)` (skips the calling test with
  the setup message when `~/.lbdb` is absent), `UiPrefsFiles(home)` (the
  one place outside the prefs packages that may NAME the files, so tests
  elsewhere never hold the literals — rule 5.5a′),
  `NewDriver(d)` (`Client` typed, `Raw` for streams, `Stream` with the
  status/content-type check before decoding), `Scenarios` + `RunAll`,
  `DaemonDir()`. `scenarios_test.go` holds the fixture test, the
  scenario run and the manifest coverage test (the Go half of two-sided
  coverage; the UI's half is
  `agent-jk/ui/tests/unit/conformance-coverage.test.ts`).

09: `BuildDaemon` and `SeedFakeHome` are back by reference — 07 had
deleted them as "only the donor's CLI tests use them"; the CLI moved into
the product and its conformance-driven tests call them. The CLI's
lifecycle tests take the vendored LadybugDB extensions from
`VendoredExtensionsDir()` (the one place that path is known). The CLI's
conformance tests run against the PRODUCT target.
