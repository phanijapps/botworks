# Design

> Planning artifact. Revised after the adversarial review (G1, 2026-11-29,
> zbot-reviewer — five P1, ten P2, findings.md): readiness refuses a busy
> address and watches the child's exit; foreground delivers SIGTERM, never
> ctx-kill; the detached test cannot leak a daemon; the env-less home
> assertion targets the fake HOME; the prefs paths come from the suite;
> `task build` does NOT leave `backend/zbotd`; `--home` is absolutized;
> only the appended log lines are shown; polling goes through the typed
> client; `cmd/zbot`'s unit tests must run under `task test` (its TestMain
> currently exits before them). Decisions D-M1–D-M6 were RECOMMENDED and are
> TAKEN as recommended (operator, 2026-11-29: "apply").

## Context (measured — file:line)

**The daemon's command line** is one flag: `-home` (`cmd/zbotd/main.go:52`);
its address comes only from `config.yaml` `server.address` (`:321`), so a
CLI cannot choose it — it can only EXPECT one. A fresh home bootstraps a
VALID config (`engine: eino`, `engine_loop: adk`, `server.address:
127.0.0.1:8787` — probe, 2026-11-28; `config/defaults.go:29`), so `daemon
start --home <empty>` works on first run. Two server files resolve the home
as `ZBOT_HOME` → `~/.zbot` and ignore `--home` (`ui_preferences_handlers.
go:32–41`, `distillation_handlers.go:17–24`); `config.ResolveHome` is flag →
env → `~/.zbot` (`config/resolve.go:23–33`). The daemon logs to stderr
after startup (`main.go:372`); a Go program dies of SIGPIPE on an
unhandled `EPIPE` on fd 1/2 (`os/signal` docs) — a detached child whose
stderr is the CLI's pipe dies on its first log line once the CLI exits.
SIGINT/SIGTERM are the daemon's graceful shutdown (`main.go:54–57,
365–369`). `resolveVendored` walks `third_party/ladybug-ext` relative to
the cwd (`chitta/internal/ladybug/db.go:486–489`), honoring `ExtensionDir`
first (`:480`), which nothing sets. The suite's fixture builds the daemon
with cgo into a temp dir and seeds a fake HOME from `~/.lbdb`
(`internal/apiconformance/daemon.go`). `task build` is `go build ./...`,
which DISCARDS the result (Taskfile.yml:16–21; `go help build`); the
daemon lands at `backend/zbotd` only via `cd backend && go build -o zbotd
./cmd/zbotd` (a tracked artifact — never commit a rebuild) or at
`tmp/air/zbotd` under air (`.air.toml:8–10`). `os.Executable()` resolves a
symlinked invocation on Linux (/proc/self/exe) but may not on macOS.

## Goals / Non-Goals

**Goals:** start and check the daemon from the CLI without the two traps
(the ignored `--home`, the SIGPIPE); a daemon that starts from any cwd
when run from where `task build` puts it; the lifecycle proven by tests
that run the real daemon through the real command. **Non-Goals:**
`daemon stop` (no endpoint — SIGTERM the printed pid; gap
`daemon.shutdown`); the `chitta.extension_dir` key (gap
`daemon.extension-discovery`); a Windows detached mode; installing or
supervising the daemon (launchd/systemd units).

## Decisions — all taken as recommended (operator, 2026-11-29: "apply")

- **D-M1 Scope.** `daemon start [--home DIR] [--daemon PATH] [--address
  URL] [--foreground] [--timeout 15s]` and `daemon status`. The binary is
  `--daemon`, else `zbotd` on `PATH`; the not-found message names
  `cd backend && go build -o zbotd ./cmd/zbotd`. `--address` is the
  address the CLI EXPECTS (the daemon's documented default bind unless
  given) — the daemon's own config decides where it listens, and the CLI
  never reads `<home>/config.yaml` to learn it.
- **D-M2 The child's environment — never re-implement a resolution
  rule.** `--home` is absolutized ONCE by the CLI (`filepath.Abs`; a value
  starting with `~` is a usage error — the shell does not expand it and
  the daemon would bootstrap `<cwd>/~`), and that one absolute string is
  the flag, the env and the log path. With `--home`: pass `--home <dir>`
  AND set `ZBOT_HOME=<dir>` (the P1: two files honor only the env; the
  daemon never changes directory, so `Abs(dir)` and `dir` name the same
  file). Without it: set nothing; the
  daemon resolves flag → env → `~/.zbot` itself, and whatever `ZBOT_HOME`
  the operator has is inherited. `HOME` is left alone (the tokenizer cache
  and `~/.lbdb` are the operator's). cwd is inherited — plus D-M5 makes it
  not matter for `backend/zbotd`.
- **D-M3 Detached on POSIX.** `Setsid` (a new session), stdin →
  `/dev/null`, stdout + stderr = one `*os.File` opened `O_APPEND` 0o600 on
  `<home>/zbotd.log` — the CLI's OWN redirection, never a wrapper writer
  (the SIGPIPE P1: `os/exec` passes the fd, creates no pipe and no copying
  goroutine, so nothing of the CLI's survives `Start()`). The log's size
  is `Stat`ed before `Start`, and the timeout message shows only what THIS
  run appended ("+N earlier lines"). The home for the log: `--home` if
  given, else the daemon's resolution — which the CLI must not
  re-implement… so without `--home` the log goes to the daemon's stderr as
  the operator's environment routes it? No — a detached child with an
  inherited stderr that is a terminal pipe has the same SIGPIPE hazard
  when the terminal closes. Decision: detached mode REQUIRES `--home`
  (the log needs a home); `--foreground` works without one. The pid is
  printed. `--foreground`: `exec.Command` — NEVER `CommandContext`, whose
  default cancellation is SIGKILL — attached, Ctrl-C → an explicit SIGTERM
  through `proc_unix.go` (`proc_windows.go`: a no-op, the console already
  delivered Ctrl-C), the daemon's graceful shutdown, exit 130 after it
  exits (a 15 s bound, then SIGKILL). Windows: `--foreground`
  only (detached answers "unsupported on Windows; use --foreground").
  The one file the CLI creates under the home is that log (the spec's
  carve-out); it is read only for the timeout message.
- **D-M4 Readiness.** BEFORE spawning, `API.Health` at `--address`: if
  anything answers, refuse — "a daemon already answers at <address>; not
  starting a second one (stop it, or pass --address)", exit 1. Then poll
  through the CLI's typed `API.Health` (never a hand-rolled `http.Get`)
  every 100 ms up to `--timeout`, checking between polls a `Wait`
  goroutine's `done` channel: a child that exits ends the wait at once —
  "zbotd exited (status N)" plus the lines it appended, exit 1. Success
  prints `zbotd <pid> at <address>`, exit 0. A timeout says the daemon is
  STILL RUNNING with its pid ONLY if it is, prints the appended lines
  (in `--foreground` there is no log: it says so), exits 1, and NEVER
  kills it (a slow start may still succeed; the operator decides).
  "detached requires `--home`" is a usage error (exit 2). `status` =
  `health`'s output, exit 1 when unanswered.
- **D-M5 The exe-dir extension lookup.** `resolveVendored` becomes
  `resolveVendoredFrom(exeDir, file)` searched in order: `ExtensionDir`,
  `<exeDir>/third_party/ladybug-ext`, `<exeDir>/../third_party/ladybug-ext`,
  then the cwd walk (unchanged) — the binary and its `third_party` are
  version-coupled, so the exe dir outranks a cwd from another checkout;
  `exeDir` comes from `os.Executable()` + `filepath.EvalSymlinks` (the
  macOS case), and when either fails the exe entries are skipped (an
  empty `exeDir` must not degrade into the cwd's first entry). `backend/
  zbotd` therefore starts from any cwd; `~/go/bin/zbotd` still does not
  (the config key is the gap). A unit test pins the order and the empty-
  exe case on a temp tree.
- **D-M6 Tests.** The suite's fixture exports `BuildDaemon(ctx, tb)`,
  `SeedFakeHome(ctx, tb, fakeHome)` (it SKIPS the test itself with the
  "run task setup:chitta" message when `~/.lbdb` is absent) and
  `UiPrefsFiles(home) (doc, epoch string)` — the paths the suite is
  allowed to name (rule 5.5a′ stays tight; `cmd/zbot`'s tests never
  contain the literals). In `cmd/zbot/lifecycle_test.go` (each test
  skips unless `ZBOT_CONFORMANCE=1` — and `cmd/zbot`'s `TestMain` no
  longer exits before `m.Run()`, so its unit tests run under `task
  test`): the harness clears `ZBOT_HOME`/`ZBOT_ADDRESS` (`t.Setenv`)
  and uses a temp home with `config.yaml` pinning a free port and
  `vault_root`, a seeded fake HOME. (a) `daemon start --foreground`:
  health answers; a real SIGTERM → the REAPED exit status is 0
  (`os.FindProcess(pid).Wait()` — `kill(pid, 0)` succeeds on a zombie),
  bounded 15 s then SIGKILL; (b) detached: the printed pid is group-killed
  from `t.Cleanup` BEFORE any assertion that can `Fatal` (a `Setsid`
  child is in its own group: pid = pgid) — `status` healthy, the log
  under the home, SIGTERM → reaped; (c) a FRESH home on the default bind,
  skipped with a message naming what listens on 8787 when it is taken;
  (d) `--home` reaches every file: after a GET + PUT through the started
  daemon, `UiPrefsFiles(home)` exist under the given home and the
  env-less target — `<fakeHome>/.zbot` — does NOT exist (the real
  `~/.zbot/config` snapshot stays as belt-and-braces). Unit tests (no
  daemon): the env/args matrix (incl. `~` rejected, relative absolutized),
  the log-path rule, the Windows message (defined in `lifecycle.go`,
  returned from `proc_windows.go`), the timeout message's shape, the
  busy-address refusal, the exited-child message.

## Risks / Trade-offs

1. **[A detached daemon outlives the terminal with no supervisor]** → by
   design for slice 1 (a desktop app's daemon); the pid is printed; `stop`
   is SIGTERM until an endpoint exists (gap).
2. **[The default bind collides with a running dev stack]** → the test
   for the fresh-home default is skipped when 8787 is taken, naming what
   listens; under `task verify` (stack stopped) it runs; the operator
   passes `--address` or a config with another bind. A leaked detached
   daemon from a failed test cannot survive: the group kill is registered
   in `t.Cleanup` before the first assertion.
3. **[The exe-dir lookup changes a chitta package]** → the LadybugDB
   suite (`task test:chitta:ladybug`) keeps passing; `ExtensionDir` wins.
4. **[The log grows unbounded]** → no rotation in slice 1 (noted in the
   doc); the operator's logrotate can take the path.
5. **[The `--home`-required-for-detached rule surprises]** → the error
   says why and points at `--foreground`.

## Migration Plan

Additive; the daemon change is a lookup order. Rollback = revert.
