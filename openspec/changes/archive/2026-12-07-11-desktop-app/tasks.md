# Tasks

A thin shell with a thick obligation: nothing of the daemon moves, and the
window must never be the reason the tree stops being headless-testable.
Per commit: the touched units green; the oracles are `task gates`,
`task test:desktop` (the sidecar tests and the real-product run) and the
operator's own eyes on the window.

## 1. The module and the process manager

- [x] 1.1 Worktree. `desktop/` as module `zbot/desktop` (go.mod with
  `github.com/wailsapp/wails/v3 v3.1.0`, `replace zbot/daemon => ../daemon`
  like the other clients). **Not a `go.work` member** — measured during
  1.1: with it in the workspace, MVS selects a charmbracelet/x/ansi →
  clipperhouse/displaywidth pair that does not type-check here, breaking
  the cross-module deadcode run for every other module. go.work and the
  dev-workspace spec record it; `desktop/AGENTS.md` and `desktop/sidecar/AGENTS.md`
  saying what lives where and why it is a client.
- [x] 1.2 `desktop/sidecar` — plain Go, no cgo, no Wails: `Start(spec Spec)`
  resolves the binary (beside the executable, `-daemon` override), starts
  it with `-home`, passes its output through to the shell's stderr while
  keeping the last lines; `WaitReady(ctx)` polls `apiclient.GetHealth` until
  200 or the deadline and returns the address; `Stop()` is `SIGTERM`, a
  10 s wait, `SIGKILL`, reaps, idempotent. Errors name the binary, the
  deadline and the last output lines.
- [x] 1.3 The sidecar's tests (`-tags nogui`), with a fake daemon that is
  the test binary re-executed (`KARTA_FAKE_DAEMON=1`): ready → address;
  never ready → timeout error with the output; Stop reaps and is
  idempotent; the child gets the `-home` the shell was given.

## 2. The window

- [x] 2.1 `desktop/main.go` behind `//go:build !nogui` (+ a `nogui` stub
  that says how to build the window): flags `-home`, `-daemon`,
  `-timeout` parsed before anything GUI; `application.New` with one
  webview window (Karta, 1440×900, min 1024×700) showing an inline
  "Starting Karta" page; on readiness `SetURL(address)`; on failure an
  inline page with the error and how to run the product from a terminal.
- [x] 2.2 Shutdown owned: window close and `SIGINT`/`SIGTERM` both call
  `Stop` before the process exits; `ApplicationShouldTerminateAfterLastWindowClosed`.
- [x] 2.3 `task build:desktop`: `build:agent-jk` (UI embedded) then
  `go build -tags $(DESKTOP_TAGS)` into `desktop/bin/`, the product copied
  beside the shell; `DESKTOP_TAGS ?= gtk3` with the prerequisite comment.

## 3. The rules and the tasks

- [x] 3.1 `scripts/gates.sh` rule 6.5: desktop's production closure under
  `zbot/` is exactly `zbot/desktop` + `zbot/daemon/apiclient`; nothing
  imports `zbot/desktop`. Plant-falsified both ways (a shard import under
  desktop; a desktop import elsewhere), fail-closed on `go list` error and
  empty closure.
  **2026-12-06, both plants run and recorded (review round):** (A) a
  RESOLVING shard import under desktop (plant file, then `go mod edit` +
  `go mod tidy` so it resolves) → `rule 6.5: the window reaches beyond
  itself and the generated client: zbot/shard/memory/textutil` — by name.
  (B) a `zbot/desktop/sidecar` import in agent-jk → `rule 6.3: agent-jk: go
  list failed: … package zbot/desktop/sidecar is not in std` AND `rule 6.5:
  something imports the window (a client is never composed):
  …/agent-jk/wards/plant.go` — by name. Plant B also exposed that 6.4's and
  6.5's `below_out=$(go list …)` were unguarded under `set -e` (a failing
  `go list` exited the script before 6.5's own line printed) — guarded now.
  The AC4 plant (an UNresolvable shard import) only reaches the fail-closed
  "go list failed" line; these two reach the filters.
- [x] 3.2 `scripts/hygiene-gates.sh`: MODULES += `desktop`; the lint row
  lints desktop with the tag (a run without the headers fails closed, never
  counts zero); panics exempts the window's two main files by name
  (`desktop/main.go`, `desktop/main_nogui.go`); deadcode measures
  from the `karta` root too.
- [x] 3.3 Taskfile: `build:desktop`, `test:desktop` (`go test -race -tags
  nogui ./...` then the env-gated real-product run), `lint:desktop`; `lint`,
  `verify` and the test/LOC/AGENTS.md gates cover the module.
- [x] 3.4 `go-rules.md` 6.5; root `AGENTS.md` map (`desktop/` landed) and
  Verification (the placeholder replaced by `build:desktop` +
  `test:desktop`); README "Run it" gains the window.

## 4. The record

- [x] 4.1 The real-product run (`KARTA_DESKTOP_CONFORMANCE=1`, inside
  `test:desktop`): the sidecar starts the real `agent-jk` in a throwaway
  home, `/healthz` → address, `GET /` serves the embedded shell, `Stop`
  returns after exit and the port is closed. Prints `desktop conformance: ok`.
- [x] 4.2 Spec delta `desktop-app` validated **2026-12-06:** the one-shot printed `ALL ACS MET` (exit 0, 15 min 08 s) on `182f0dc` — five ACs then `task verify` with `build:desktop` + `test:desktop` ; the AC one-shot prints
  `ALL ACS MET` on `task verify`.
- [x] 4.3 Each AC verified to FAIL first **2026-12-06:** each AC's block FAILED alone on `main`@`415e18d` (recorded in ACCEPTANCE.md) and PASSES on the branch; three AC forms amended from running them (ACCEPTANCE.md). The operator path was also run for real under Xvfb: the window started the product in a throwaway home, `/healthz` 200 after ~1 s, `GET /` served the shell, exactly one `karta` and one `agent-jk`, SIGTERM → both gone, port closed; a root-window capture shows the product's UI rendered in the window. (ACCEPTANCE.md).

## 5. Review and hardening

- [ ] 5.1 Read-only `zbot-reviewer` over the change scope; every P0/P1 fixed,
  each finding re-verified by running.
- [ ] 5.2 `task verify` green after the fixes.
- [x] 5.3 Review round (zbot-reviewer, 2 P1 + 14 P2): every finding fixed or
  answered by running — the deleted `Done`/`Tail` names out of the sidecar's
  AGENTS.md; the ratified layout doc (tree line, 6.5 row, the go.work
  exception) and the scout roster corrected; deterministic tests for every
  launch/close interleaving (a gated fake product replaced a 150 ms sleep);
  the exit-before-goroutine-resumes orphan window closed with an in-flight
  launch WaitGroup; `Stop` bounded after a failed kill; the `-address` hint
  for `:8787` and `[::1]:8787`; `Spec.Output`'s concurrency contract
  documented and the test made safe; the panics exemption narrowed to the
  two main files; rule 3.1 covers `test:desktop`; `task fmt`/`task test`
  cover the window; README names the webkit prerequisite; the
  dev-workspace delta says `GOWORK=off` for the window (the go command
  refuses a module outside the workspace otherwise — run); the error page
  puts the product's output in `<pre>`; rule 6.5's filter accepts
  subpackages at any depth and only whole test names.
- [x] 5.4 `task verify` green after the fixes — the one-shot printed `ALL ACS MET` (exit 0, 14 min 33 s) on `2a1b007`. The X-button close path
  (WindowClosing → Quit → Run returns → the deferred close) has no recorded
  run: this machine has no xdotool/wmctrl to send a close to an Xvfb window;
  it is verified by reading Wails v3.1.0's internals and is the operator's
  acceptance step.
