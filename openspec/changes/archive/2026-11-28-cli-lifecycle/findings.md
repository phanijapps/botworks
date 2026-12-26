# Findings — cli-lifecycle

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-29)

No P0. Five P1, ten P2; every one fixed in the plan before apply.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | Readiness could report success with a dead pid, and "still running" for an exited process — a bind failure surfaces only through `errCh` after the "listening" line (`main.go:370–379`) | Fixed: refuse a busy address BEFORE spawning (through `API.Health`); a `Wait` goroutine's `done` checked between polls ("zbotd exited (status N)" + appended lines, exit 1); "still running" only if it is; spec scenarios "A daemon already answers" and "The daemon exits before it answers" |
| 2 | P1 | Foreground Ctrl-C could SIGKILL (`exec.CommandContext`'s default) and test (a) could not tell | Fixed: `exec.Command` never `CommandContext`; an explicit SIGTERM via `proc_unix.go`; test (a) asserts the REAPED exit status 0, 15 s bound |
| 3 | P1 | Test (d)'s "operator's `~/.zbot/config` unchanged" is vacuous under the fake HOME | Fixed: assert the env-less target (`<fakeHome>/.zbot` absent); the real-home snapshot stays as belt-and-braces |
| 4 | P1 | A failed detached test would leak a session-leader daemon and make the 8787 skip permanent and silent | Fixed: the printed pid group-killed from `t.Cleanup` BEFORE any Fatal-able assertion; the skip names what listens; reaped via `os.FindProcess(pid).Wait()` |
| 5 | P1 | The planned `ui.yaml` assertion in `cmd/zbot` would fail gate 5.5a′ | Fixed: `apiconformance` exports `UiPrefsFiles(home)`; the suite keeps the gate tight |
| 6 | P2 | "`task build` leaves `backend/zbotd`" is false — `go build ./...` discards | Fixed in D-M5, the proposal, tasks and (at apply) cli.md + the `--daemon` message |
| 7 | P2 | Resolve symlinks; skip the exe entries when `exeDir` is empty; the exe dir outranks the cwd walk (version-coupled) | Fixed: `EvalSymlinks`; the empty case pinned; the new order |
| 8 | P2 | A relative or `~` `--home` makes flag, env and log agree only by accident | Fixed: absolutized once; a leading `~` is a usage error |
| 9 | P2 | Appending makes "the last 20 lines" the previous run's | Fixed: `Stat` before `Start`; only this run's lines (+N earlier); 0o600 |
| 10 | P2 | Say how readiness polls (the typed client, never `http.Get`); never read `config.yaml` for the bind; foreground has no tail; "detached requires --home" is a usage error | Fixed: D-M4 |
| 11 | P2 | `SeedFakeHome(fakeHome) error` cannot skip; the fresh-home scenario needs a stated skip | Fixed: `SeedFakeHome(ctx, tb, fakeHome)` skips itself; the scenario says "where the daemon's setup step has been done" |
| 12 | P2 | `cmd/zbot`'s `TestMain` exits before `m.Run()` without `ZBOT_CONFORMANCE=1` — its unit tests NEVER run under `task test` (a defect in cli-foundation as shipped) | Fixed: in scope — the exit is dropped; each opt-in test skips itself |
| 13 | P2 | Two spec sentences over-constrain ("formatting of the contract's answers" vs the pid/log tail; the flag+env workaround written as the permanent rule) | Fixed: scoped to "commands that ask the daemon"; the home rule restated as the invariant |
| 14 | P2 | Test mechanics: zombies vs `kill(pid, 0)`; the operator's `ZBOT_HOME`/`ZBOT_ADDRESS` reaching the child; a `_windows.go` symbol in a Linux unit test | Fixed: reap with `Wait()`; `t.Setenv` clears both; the Windows message defined in `lifecycle.go` |

Parent's own pre-answers (the reviewer has no shell): the only
home-resolution paths besides `ResolveHome` are the two server files
(`ui_preferences_handlers.go:36–40`, `distillation_handlers.go:18–22`) —
the other `os.UserHomeDir` sites derive the vault default, the fastembed
cache and an MCP path, none the daemon home; `os.Executable()` resolves a
symlinked invocation on Linux (`/proc/self/exe`), macOS may not — hence
`EvalSymlinks`.

## Implementation notes (apply, 2026-11-29 — operator: "apply", D-M1–D-M6 taken as recommended)

| # | What | Why |
|---|---|---|
| 1 | The unit-test fixture for the exe-dir lookup collided with itself twice (`<root>/nowhere/../third_party` IS the `bin/..` dir; `ExtensionDir` names the directory that HOLDS the file) | the fixture, not the code — and a reminder that the override's semantics are "the dir with the file", unchanged |
| 2 | `daemon start`'s health probe is the `newHealthAPI` seam (the daemon it STARTS, not the root's provider) | the busy-address refusal is unit-testable with a fake |
| 3 | Option validation runs BEFORE the binary lookup (home → detached rule → address → binary) | a bad address must be a usage error even when `zbotd` is not installed |
| 4 | **The foreground stop signaled a process GROUP by pid** — a foreground child shares OUR pgid (no Setsid), so `kill(-pid)` hit nothing, the grace fell to an equally lost SIGKILL and the wait blocked forever (the test hung) | the foreground stop goes through the child's handle (`Process.Signal(SIGTERM)` → `Process.Kill()`); the group kill is the detached case only (the tests' cleanup / the operator's `kill`) |
| 5 | **The foreground "exited before" branch discarded the Wait error and always reported status 0** | errcheck caught the discard; `exitCode(err)` now reads the real status |
| 6 | The lifecycle tests are `//go:build !windows` (they signal by pid) while the unit tests are portable; `GOOS=windows go vet ./cmd/zbot/` is green | |
| 7 | The harness links the repo's `third_party/` next to the fixture's binary | exercises D-M5's exe-dir lookup from `cmd/zbot`'s cwd, where the cwd walk would miss |

Verified: `ladybug` resolver test + the LadybugDB suite green; the suite
(apiconformance) green with the exported helpers; `cmd/zbot` — 13 unit
tests run under plain `go test` (the TestMain exit is gone; the opt-in
tests skip), and under `ZBOT_CONFORMANCE=1 -race`: the suite, the commands
end to end, and the lifecycle tests (foreground graceful stop → reaped
status 0; detached + status + the log + `ui.yaml` under the given home and
NOT under the env-less target + SIGTERM → gone; the refusal of a second
daemon; the fresh home on the default bind — skipped while the dev stack
holds 8787, run under `task verify`). An end-to-end probe: a binary with
its own `third_party/` started from `cwd=/tmp` answered health.

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-29)

No P0. One P1, eight P2; all fixed.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | A TIMED-OUT detached start leaks the daemon: the timeout report prints the pid in a shape `pidRe` does not match, and the test's `Fatalf` fires before the cleanup registers (lifecycle_conformance_test.go:210–214) — the G1 #4 class again | **Fixed**: `reap(t, printed)` matches ANY `zbotd <pid>` shape (success, timeout, interrupted) and registers the group kill inside `runDetached`/`runForeground` BEFORE they return; `pidFrom` only asserts the success line |
| 2 | P2 | `--foreground` had no timeout report (the design/spec/doc promised one); `appendedLog("")` was dead code | Fixed: the foreground reports once after the deadline (`timeoutMsg` with "no log: the daemon ran in the foreground") and stays attached |
| 3 | P2 | Ctrl-C during the busy probe spawned the daemon anyway; the probe had no bound (a non-routable address hung until Ctrl-C) | Fixed: `ctx.Err()` checked after the probe; the probe bounded by `--timeout`; the detached `ctx.Done` branch prints the pid + log path |
| 4 | P2 | Windows: Ctrl-C never reached the stop path (`context.WithCancel`, no `signal.Notify`); detached mode created the log before refusing | Fixed: `signal.NotifyContext` on both platforms (`terminateProcess` a no-op on Windows — the daemon gets the console event); `setNewSession` hoisted right after `exec.Command` |
| 5 | P2 | The timeout/exited message shapes had no test | Fixed: `exitedMsg` / `timeoutMsg` factored + unit-tested; `TestDaemonStartReportsAnEarlyExit` drives the exited path end to end with the test binary as the "daemon" (unknown `--home` → exit 2), portably |
| 6 | P2 | tasks.md 3.2 claimed "naming what listens" and a real-home snapshot not in the diff | Fixed: the skip names the address, the error and how to name the listener; the snapshot dropped (G1 #3: vacuous under the fake HOME) |
| 7 | P2 | tasks.md 5.2 `[x]` with no recorded run | Recorded: `task verify` with the stack stopped, 2026-11-29 21:19 — exit 0 (below); re-run after the final edit |
| 8 | P2 | Stale text: main.go's "lifecycle is the cli-lifecycle slice"; exit 130 "during `watch`" only (×2); `ExtensionDir`'s doc; product-context "start|status follow"; the proposal's `task build` and "two helpers"; "14 unit tests" | All fixed (13 unit tests) |
| 9 | P2 | Cosmetics: `_ = time.Second` ×2; `/bin/true` not portable; `filepath.Join(ExtensionDir)` no-op | All fixed (`os.Executable()` stands in for the daemon) |
