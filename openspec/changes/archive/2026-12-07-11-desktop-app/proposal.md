# Proposal

## Why

Karta is a desktop product ("a local-first agent workspace", root `AGENTS.md`;
the locked stack names the "Wails v3 shell") that today runs as a daemon plus a
browser tab: `task build:agent-jk` → `./agent-jk/bin/agent-jk`, then open
`http://127.0.0.1:8787/`. The constitution reserves `desktop/` for the thin native window (root
`AGENTS.md`, Repository Map: "desktop/ — Wails v3 shell (thin)"; its
Verification section carried a placeholder for the day it lands). The operator wants the product as a
window, not a tab.

Nothing of the daemon changes. The product binary already serves its UI
(`daemon/server.MountUI`, 09) and already takes `-home`. What is missing is the
window around it: something that starts the product, shows "starting" until it
is ready, points a webview at it, and takes the product down with the window.

## What Changes

**A new client, `desktop/` — module `zbot/desktop`, binary `karta`.** It is the
fourth client of the contract (after the embedded UI, the CLI and the
conformance suite) and the constitution's rule for clients binds it: it
consumes the daemon over the contract and nothing else. Concretely:

1. **It runs the product as a child process, never in-process.** The shell
   resolves `agent-jk` beside its own executable (`desktop/bin/agent-jk`, the
   same side-by-side convention the CLI uses for the daemon; overridable with
   `-daemon PATH`), starts it with `-home <home>`, and owns its lifetime. The
   alternative — importing the product's composition into the shell — would
   make `desktop/` a second composer and an importable product, both of which
   the constitution forbids (rule 6.3/6.4). A client launches; it does not
   compose.

2. **Readiness is the contract's.** The shell polls `GET /healthz` through the
   generated client (`daemon/apiclient.GetHealth`) — not a raw socket probe —
   with a 90 s default (a first boot bootstraps `~/.zbot` and may fetch), and
   then navigates the webview to the product's `server.address`.

3. **The window is Wails v3.1.0** (`github.com/wailsapp/wails/v3`, released
   2026-11-01, the first stable v3; Go ≥ 1.26). On Linux v3 defaults to the
   GTK4/WebKitGTK-6.0 backend and keeps the GTK3 stack behind `-tags gtk3`
   (`gtk+-3.0`, `webkit2gtk-4.1`). Measured on the development machine: gtk
   3.24.50 and webkit2gtk-4.1 2.52.3 are installed, the v3.1.0 application
   package and CLI compile and run with `-tags gtk3`, and the default backend
   does not link (no gtk4). The build therefore uses `-tags gtk3` through a
   Taskfile variable, documented as the Linux prerequisite pair; a machine with
   the gtk4 pair drops the tag.

4. **Built by the Taskfile, not by the `wails3` CLI.** `go build -tags gtk3`
   is the whole build — the CLI is a scaffolding and dev-loop tool and would
   add an npm step the shell does not need (it has no frontend of its own; the
   product serves the UI). Every binary in this tree builds from `task`, and so
   does this one.

5. **Headless-testable by construction.** The process management — start,
   readiness, URL, stop-with-grace — lives in `desktop/sidecar`, a plain Go
   package with no Wails and no cgo, tested with a fake daemon (the test
   binary re-executes itself as one). The Wails import lives only in the
   shell's `main.go` behind `//go:build !nogui`, so `go vet`/`go test` run
   without webkit headers under `-tags nogui`; the GUI file is linted WITH the
   gtk3 tag so it is never unchecked.

6. **Shutdown is owned.** Window close → `SIGTERM` the product, wait up to
   10 s, `SIGKILL`; the shell's own `SIGINT`/`SIGTERM` do the same. No orphan
   daemon outlives the window.

7. **A new boundary rule, 6.5**, enforced by `scripts/gates.sh` both ways and
   plant-falsified: `desktop`'s production closure under `zbot/` names only
   `zbot/daemon/apiclient` and itself (never zh, never a shard, never the
   daemon's server or boot); nothing in the tree imports `zbot/desktop`. The
   hygiene ratchet measures it (deadcode from the `karta` root, lint with the
   tag, panics exempting its two main files by name). Go-rules gain 6.5's text.

8. **The record.** A conformance-style test (env-gated inside
   `task test:desktop`) starts the REAL product through the sidecar in a
   throwaway home, waits on `/healthz`, fetches `/` and expects the embedded
   shell, then stops it and expects the port closed — the shell's contract with
   the product, proven without a display. The window itself is the operator's
   acceptance: `task build:desktop && ./desktop/bin/karta` shows Karta in a
   window. The capability is recorded as `desktop-app` (the existing
   `desktop-shell` spec is the web UI's visual language, not the native
   wrapper).

Out of scope, deliberately: a tray, custom menus, an updater, packaging
installers, multi-instance handling, a splash screen beyond the inline
"starting" page, and any UI of the shell's own. Thin means thin.

## Impact

- **New module** `desktop/` (`zbot/desktop`): `main.go` (+ a `nogui` stub),
  `sidecar/` with its tests, `AGENTS.md` files, `go.mod` requiring
  `github.com/wailsapp/wails/v3 v3.1.0` and replacing `zbot/daemon/apiclient`
  like the other clients.
- **Gates and hygiene:** `scripts/gates.sh` rule 6.5 (and 5.2/1.1 over the new
  module automatically); `scripts/hygiene-gates.sh` MODULES += `desktop`, the
  lint row's per-module tag, the panics exemption for its two main files by name, the deadcode run from its own module.
- **Taskfile:** `build:desktop` (product with its UI + the shell beside it),
  `test:desktop` (`-tags nogui` unit tests + the env-gated real-product run),
  `lint:desktop`; `verify` runs all three; `lint` runs the lint.
- **Docs:** README "Run it" gains the window; root `AGENTS.md` Repository Map
  marks `desktop/` landed and its Verification placeholder is replaced by the
  real tasks; `go-rules.md` 6.5.
- **Spec:** ADDED capability `desktop-app`.
- **Constitution:** no rule changes — rule 3 ("clients consume the daemon over
  the contract") is what this change obeys; the map already reserves the
  directory.
- **Prerequisite (Linux):** `libgtk-3-dev` + `libwebkit2gtk-4.1-dev` (present
  on the development machine), or the gtk4 pair with the tag dropped. Without
  them `task build:desktop` fails at cgo, saying which `pkg-config` names it
  could not find.

## Amendments (2026-12-06, during implementation)

- **Not a workspace member.** The proposal implied `desktop/` would join `go.work`
  like the other modules. Measured: with it in the workspace, MVS selects
  `charmbracelet/x/ansi v0.11.4 → clipperhouse/displaywidth v0.7.0` for every
  module, that pair does not type-check on this toolchain, and the cross-module
  `deadcode` run over zh/shards/daemon/agent-jk failed. The window builds
  standalone (`GOWORK=off`) like every binary; the gates and the hygiene
  ratchet measure it from its own directory; `go.work` and the dev-workspace
  spec record the exception.
- **`-address` does not configure the product.** The first real run showed the
  product listening on its configured `127.0.0.1:8787` while the shell polled
  a port passed on the command line — the flag names where the shell waits,
  which must match `server.address` in `<home>/config.yaml` (the CLI's
  `--address` has the same meaning). The readiness error now reads the
  product's own "listening on …" line and names the mismatch and both fixes.
