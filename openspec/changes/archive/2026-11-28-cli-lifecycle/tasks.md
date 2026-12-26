# Tasks

## 0. Decisions (operator) — D-M1…D-M6 in design.md

- [x] 0.1 Decided (operator, 2026-11-29: "apply"): D-M1…D-M6 AS RECOMMENDED —
  scope (start|status; no stop), the child's env rule (ZBOT_HOME with
  --home, nothing without), detached on POSIX requires --home (the log),
  readiness/timeout semantics (never kill on timeout), the exe-dir
  lookup order, the test plan. Verify: the taken wording recorded here
  and in design.md.

## 1. The daemon's exe-dir extension lookup

- [x] 1.1 `chitta/internal/ladybug/db.go`: `resolveVendoredFrom(exeDir,
  file)` with the order ExtensionDir → `<exe>/third_party/ladybug-ext` →
  `<exe>/../third_party/ladybug-ext` → the cwd walk; `exeDir` =
  `os.Executable()` + `EvalSymlinks`, the exe entries skipped when empty;
  `resolveVendored` calls it. Verify: a unit test on a temp tree pins the
  order and the empty-exe case; `task test:chitta:ladybug` green; `task
  gates:backend` OK.

## 2. The fixture's exported helpers

- [x] 2.1 `internal/apiconformance`: export `BuildDaemon(ctx, tb)`,
  `SeedFakeHome(ctx, tb, fakeHome)` (skips the test itself with the setup
  message when `~/.lbdb` is absent) and `UiPrefsFiles(home) (doc, epoch
  string)`; the fixture uses the first two. Verify: the suite green;
  AGENTS.md's entrypoints updated.

## 3. `zbot daemon start|status`

- [x] 3.1 `cmd/zbot/lifecycle.go` + `proc_unix.go` / `proc_windows.go`:
  `daemon start` per D-M2/M3/M4 — `--home` absolutized once (`~`
  rejected: usage error); the busy-address refusal BEFORE spawning
  (through `API.Health`); detached = `exec.Command` + Setsid + stdin
  `/dev/null` + stdout/stderr one `*os.File` `O_APPEND` 0o600 on
  `<home>/zbotd.log` (requires `--home`: usage error), the log `Stat`ed
  before `Start`; `--foreground` = `exec.Command` attached, Ctrl-C → an
  explicit SIGTERM, exit 130 after it exits (15 s bound); readiness polls
  `API.Health` with a `Wait`-goroutine `done` checked between polls (an
  exited child → "zbotd exited (status N)" + its appended lines, exit 1);
  the timeout message = only this run's appended lines, "still running as
  pid N" only if it is; `daemon status` (= health, exit 1 when
  unanswered). Also: drop `cmd/zbot`'s `TestMain` early exit — each
  opt-in test skips itself, so the unit tests run under `task test`.
  Verify: unit tests over the env/args matrix, the log-path rule, the
  Windows message (defined in `lifecycle.go`), the timeout/exited/busy
  messages' shapes; `GOOS=windows go vet`; `go test ./cmd/zbot/` runs the
  unit tests without the env var.
- [x] 3.2 The opt-in lifecycle tests per D-M6: the harness clears
  `ZBOT_HOME`/`ZBOT_ADDRESS` (`t.Setenv`); (a) foreground + a real SIGTERM
  → the REAPED exit status 0 (`os.FindProcess(pid).Wait()`), 15 s bound;
  (b) detached: the printed pid group-killed from `t.Cleanup` BEFORE any
  Fatal-able assertion, `status` healthy, the log under the home, SIGTERM
  → reaped; (c) the fresh home on the default bind, skipped with a
  message naming the address and the bind error (and how to name the
  listener) when 8787 is taken; (d) after GET + PUT, the paths from
  `UiPrefsFiles(home)` exist under the given home and `<fakeHome>/.zbot`
  does NOT exist — the env-less target, the assertion G1 #3 asked for (a
  real-home snapshot would be vacuous under the fake HOME; not taken). Verify: `ZBOT_CONFORMANCE=1 go test -race ./cmd/zbot/`
  green; `task test:conformance` green.

## 4. Docs

- [x] 4.1 `docs/development/cli.md` (the lifecycle commands, the log, the
  `--home` rule, `--daemon` and `cd backend && go build -o zbotd
  ./cmd/zbotd` — NOT `task build`, which discards; stopping by pid);
  `backend/AGENTS.md`
  ("Clients Are Contract-Only" gains the log carve-out sentence);
  `cmd/zbot/AGENTS.md` (the lifecycle entrypoints). Verify: the commands
  run as written.

## 5. Final gate (integration only)

- [x] 5.1 `task lint:backend`, `task gates:backend`, zbot-reviewer
  (terra); every P0/P1 fixed, P2s dispositioned in findings.md.
- [x] 5.2 `task verify` with the dev stack stopped (restart after); no
  `CONTRACT_CHANGE`. Verify: green, or the exception in signoff.md.

## Workflow follow-up

- `openspec archive cli-lifecycle -y`; audit `cli` (MODIFIED + ADDED);
  `openspec validate --specs`. Then the gaps' contract-first change, then
  the TUI. Update `docs/SESSION-HANDOFF.md`. Stage explicitly; push only
  when the operator says.
