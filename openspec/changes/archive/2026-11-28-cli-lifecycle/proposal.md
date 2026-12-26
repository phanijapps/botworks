# Proposal

## Why

`cli-foundation` left the lifecycle commands out on purpose: its G1 review
found two P1s in them and nothing in the conformance suite needed them.
Today a terminal user cannot start or check the daemon from the CLI, and
`zbot daemon start` has two traps waiting for a naive implementation:
the daemon's `--home` flag is IGNORED by two server files (`uiPrefsHome()`
and `distillationPath()` resolve `ZBOT_HOME` → `~/.zbot`,
`ui_preferences_handlers.go:32–41`, `distillation_handlers.go:17–24`), so a
CLI that passes only the flag would write the user's preferences into the
operator's real home; and a detached child with piped stderr dies of SIGPIPE
on its first log line after the CLI exits (`main.go:372` logs after
startup; `os/signal` documents the kill). A third fact makes the daemon
hard to start from anywhere: its vendored LadybugDB extensions are found
by a cwd-relative walk (`chitta/internal/ladybug/db.go:486–489`; the
declared `ExtensionDir` is set by nothing), so `zbotd` started outside
`backend/` or `chitta/` reports "vendored extension missing".

## What Changes

- **`zbot daemon start`** — `[--home DIR] [--daemon PATH] [--address URL]
  [--foreground] [--timeout 15s]`. Resolves `zbotd` by `--daemon` else
  `PATH`; when `--home` is given it passes `--home` AND sets
  `ZBOT_HOME` in the child's environment (the P1); when it is not, it
  sets nothing and the daemon resolves its own home (the CLI re-implements
  no resolution rule). Detached by default on POSIX: a new session, stdin
  → `/dev/null`, stdout + stderr appended to `<home>/zbotd.log` — the
  CLI's OWN redirection, the one file it creates under the home, read
  only to report a failed start (the SIGPIPE P1). `--foreground` runs
  attached; Ctrl-C is SIGTERM, the daemon's graceful shutdown. Prints the
  pid. Readiness: polls `/healthz` at `--address` (the daemon's
  documented default bind unless given) up to `--timeout`; on success
  `zbotd <pid> at <address>`; on timeout the log's tail and "still
  running as pid N", exit 1 — never killed on a timeout.
- **`zbot daemon status`** — the daemon's health at `--address`; exit 1
  when it does not answer.
- **The daemon finds its extensions next to itself** — `resolveVendored`
  also searches `<exe>/third_party/ladybug-ext` and `<exe>/../third_party/
  ladybug-ext`, so `backend/zbotd` (built in place by `cd backend && go
  build -o zbotd ./cmd/zbotd` — `task build` is `go build ./...` and
  discards) starts from any directory; `ExtensionDir` still wins; the cwd
  walk stays.
- **The suite's fixture exports three helpers** for the lifecycle tests:
  `apiconformance.BuildDaemon` (the cgo build into a temp dir),
  `SeedFakeHome` (the read-only `~/.lbdb` copy; skips the calling test
  when absent) and `UiPrefsFiles` (the prefs paths, so tests elsewhere
  never hold the literals).
- **Out of scope**: `daemon stop` (no contract endpoint — gap
  `daemon.shutdown`; SIGTERM the printed pid); the `chitta.extension_dir`
  config key (gap `daemon.extension-discovery`); a Windows detached mode
  (`--foreground` works everywhere).

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `cli`: "The CLI is contract-only" is amended for the one file `daemon
  start` owns (its redirection of the daemon's log); a new requirement
  "Daemon lifecycle" (start detached/foreground, status, the readiness
  contract, the child's environment).

## Impact

Backend: `cmd/zbot` (a `lifecycle.go`, a POSIX/Windows process split,
tests), `internal/apiconformance` (two exported helpers),
`chitta/internal/ladybug/db.go` (+ a unit test for the resolver); docs:
`docs/development/cli.md`, `backend/AGENTS.md` (the log carve-out);
`openspec/specs/cli`. No contract change. Final gate: zbot-reviewer
(terra), `task verify` with the dev stack stopped (the lifecycle tests
run inside `test:conformance`).
