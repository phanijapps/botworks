# Signoff — cli-lifecycle

## 1. What shipped
- `zbot daemon start [--home] [--daemon] [--address] [--foreground]
  [--timeout]` and `daemon status` (`cmd/zbot/lifecycle.go`,
  `proc_unix.go` / `proc_windows.go`): detached by default on POSIX (a new
  session, stdin `/dev/null`, stdout/stderr one `*os.File` appended to
  `<home>/zbotd.log` — the one file the CLI creates under the home; requires
  `--home`), `--foreground` attached with Ctrl-C = the daemon's graceful
  SIGTERM through its handle; `--home` absolutized once and passed as the
  flag AND `ZBOT_HOME` (every file lands under it); the busy-address
  refusal before spawning; readiness through the typed client with the
  child's exit watched between polls; a timeout never kills (detached
  prints the pid + log, foreground stays attached and says so); the two
  failure reports factored and unit-tested.
- `resolveVendoredFrom` (`chitta/internal/ladybug/db.go`): the exe dir
  outranks the cwd walk; symlinks resolved; the empty case skipped;
  `backend/zbotd` starts from any cwd.
- `internal/apiconformance` exports `BuildDaemon`, `SeedFakeHome` (skips
  the caller when `~/.lbdb` is absent), `UiPrefsFiles`.
- `cmd/zbot`'s `TestMain` early exit is gone: its 13 unit tests run under
  `task test`; the opt-in tests skip themselves.
- Docs: `docs/development/cli.md` (the lifecycle section),
  `backend/AGENTS.md` (the carve-out), `cmd/zbot/AGENTS.md`,
  `apiconformance/AGENTS.md`, `product-context.md`.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 5 P1 / 10 P2 → plan fixed.
- Implementation: two bugs the tests and errcheck found — the foreground
  stop signaled a process GROUP by pid (a foreground child shares ours:
  the signal hit nothing and the wait hung); the foreground "exited
  before" branch always reported status 0.
- G2 (DoD): 1 P1 (a timed-out detached start could leak past the test's
  cleanup) / 8 P2 → all fixed.

## 3. Test evidence
Unit 13/13 under plain `go test`; the suite + the commands end to end +
the lifecycle tests under `ZBOT_CONFORMANCE=1 -race`: foreground graceful
stop → reaped status 0 → gone; detached → status → the log under the home
→ `ui.yaml`/`ui.epoch` under the given home and NOT under the env-less
target → SIGTERM → gone; the fresh home bootstraps and binds the default
(runs with the stack stopped); a second daemon is refused. `ladybug`'s
resolver test + the LadybugDB suite green. `GOOS=windows go vet` green.

## 4. Verification
`task verify` with the dev stack stopped, 2026-11-29 21:28, no
`CONTRACT_CHANGE`: gates OK; codegen ×2 zero drift; vet/gofmt; golangci
0; Go suite under `-race`; budget **30.8 s**; the conformance suite under
`-race` (apiconformance 6.5 s, cmd/zbot 15.9 s incl. the lifecycle tests);
chitta LadybugDB; build; svelte-check 0; unit 63/63; Playwright 178.
Exit 0. Stack restarted.

## 5. Archive + audit
`openspec archive cli-lifecycle -y`; `cli` MODIFIED (the contract-only
requirement gains the log carve-out) + ADDED "Daemon lifecycle" (6
scenarios); `openspec validate --specs`.

## 6. Accepted limitations
- No `daemon stop` (gap `daemon.shutdown`): `kill -TERM <pid>` is the
  graceful stop; the log is not rotated.
- `~/go/bin/zbotd` still cannot find its vendored extensions from an
  arbitrary cwd (gap `daemon.extension-discovery`: the config key);
  `backend/zbotd` can.
- Detached mode is POSIX-only; Windows has `--foreground`.
