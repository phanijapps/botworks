# desktop — the Karta window

Module `zbot/desktop`, binary `karta`. THE WINDOW: a Wails v3.1.0 webview
that runs the product binary (`agent-jk`) beside it, shows "Starting Karta"
until the product answers `GET /healthz`, then shows the UI the product
serves, and takes the product down when the window closes.

**It is a client, never a composer.** It launches the product as a child
process (`sidecar/`) and talks to the daemon only through the generated
client (`zbot/daemon/apiclient`). Its closure under `zbot/` is exactly
itself + that client — gates rule 6.5, both ways; nothing in the tree
imports it. In-process composition would make this a second composer and
the product importable; the constitution forbids both (rules 6.3/6.4).

- `main.go` — the Wails app (behind `//go:build !nogui`): flags `-home`,
  `-daemon`, `-address`, `-timeout` parsed before anything GUI; one
  window (Karta, 1440×900); readiness via the sidecar, then `SetURL`.
- `main_nogui.go` — the `-tags nogui` stub, so vet/test/lint run without
  the webkit headers. The GUI file is linted WITH the real tag.
- `pages.go` — the shell's whole UI: the "starting" and "did not start"
  pages, inline HTML, no assets, no theme of its own.
- `icon-512.png` — a copy of `agent-jk/ui/public/icon-512.png` (the
  product's icon, as the window's).
- `sidecar/` — the process manager: plain Go, no cgo, tested headless
  against a fake product and (env-gated) the real one.
- `webkitprobe/` (tag `webkit`) — cgo over the system WebKitGTK, the window's
  own engine, driven from Go; `TestWindowParity` uses it to hold the
  product's UI to its design in the real engine (Xvfb-backed, self-falsifying
  with `KARTA_PARITY_PLANT=1`); `TestWindowModelMetadata` holds Settings →
  Providers' Model metadata block to the bundled snapshot's provenance.
  **One session per process**: a second `New` after a session has quit
  aborts inside GTK, so each parity test is its own `go test` in
  `task test:desktop`. `task test:desktop` clears the display
  variables so the tests never use your screen; a hand `go test -tags
  webkit,nogui` with DISPLAY set opens a real window for a few seconds.

**Build:** `task build:desktop` → `desktop/bin/karta` with
`desktop/bin/agent-jk` beside it (the product, UI embedded). Linux builds
with `-tags gtk3` (`DESKTOP_TAGS`): Wails v3 defaults to GTK4/WebKitGTK-6.0
and keeps the GTK3/WebKitGTK-4.1 stack (`libgtk-3-dev`,
`libwebkit2gtk-4.1-dev`) behind that tag. **Run:** `./desktop/bin/karta`
(closing the window ends the product; a SIGTERM to the shell does the
same, product first). The window opens maximized (13) — the product's
layout matches a maximized browser tab's on first run; the minimum stays
1024×700.

Thin means thin: no tray, no menus, no updater, no packaging, no UI of its
own beyond the two pages.
