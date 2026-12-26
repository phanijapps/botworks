# sidecar — the product's lifetime, owned

Plain Go (no cgo, no Wails): starts the product binary with `-home`, waits
until it answers the contract's `GET /healthz` through the generated client,
reports its address, and stops it — `SIGTERM`, a 10 s grace, `SIGKILL` —
returning only once the child has been reaped. The window (`desktop/main.go`)
is the only caller; everything here is tested headless.

- `sidecar.go` — `Start(Spec)`, `WaitReady(ctx)`, `Stop()`;
  `Resolve` names the product beside the shell's executable (the
  CLI's convention for the daemon). Errors name the binary, the deadline
  and the product's last output lines — the operator's first failure is
  always "the product is not there", and the error says what to do.
- `tail.go` — the last N output lines (an `io.Writer` that must report the
  FULL write: a short count stops an `io.MultiWriter` before its later
  writers — a test caught exactly that).
- `stop_unix.go` / `stop_windows.go` — SIGTERM where it exists, Kill where
  it does not.
- `sidecar_test.go` — the fake product is the test binary re-executed
  (`KARTA_FAKE_DAEMON=1`, routed in `TestMain` before any test flag is
  parsed): ready, never ready, exits early; Stop reaps and is idempotent;
  the product receives the shell's `-home`; a missing or unexecutable
  binary is refused with the hint.
- `conformance_test.go` — opt-in (`KARTA_DESKTOP_CONFORMANCE=1`, inside
  `task test:desktop`): the REAL `agent-jk` in a throwaway home, `/healthz`
  → address, `GET /` serves the embedded shell, `Stop` → the port is
  closed. Prints `desktop conformance: ok`.

Boundaries: imports `zbot/daemon/apiclient` and the standard library only.
