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
  window (Karta, 1400×840 where the work area permits); readiness via the sidecar, then `SetURL`.
- `artifact_window.go` — a separate artifact webview on the existing daemon origin. The parent window authorizes the open and acknowledges source-chat navigation before the artifact window closes.
- `main_nogui.go` — the `-tags nogui` stub, so vet/test/lint run without
  the webkit headers. The GUI file is linted WITH the real tag.
- `pages.go` — the shell's whole UI: the "starting" and "did not start"
  pages, inline HTML, no assets, no theme of its own.
- `native_attachment_drop_gtk3.go` — Linux GTK3 external file drops. The
  native drop signal is the source of the local files. The shell stages them
  through the generated daemon client and passes scoped references to the
  conversation composer. JavaScript supplies no file paths to the shell.
- `brand_generated.go`, `icon-512.png`, and `karta.desktop` are generated from the repository brand manifest. They supply the desktop title, startup copy, icon, and Linux launcher display metadata.
- `sidecar/` — the process manager: plain Go, no cgo, tested headless
  against a fake product and (env-gated) the real one.
- `webkitprobe/` (tag `webkit`) — cgo over the system WebKitGTK, the window's
  own engine, driven from Go; `TestWindowParity` uses it to hold the
  product's UI to its design in the real engine (Xvfb-backed, self-falsifying
  with `KARTA_PARITY_PLANT=1`). It checks the removal card and verifies
  that the agent creation fields and action can receive pointer input.
  `TestWindowModelMetadata` holds Settings →
  Providers' Model metadata block to the bundled snapshot's provenance.
  `TestWindowConnectorSources` checks the compact source menu and focus
  restoration against the built frontend and a loopback connector fixture.
  **One session per process**: a second `New` after a session has quit
  aborts inside GTK, so each parity test is its own `go test` in
  `task test:desktop`. `task test:desktop` clears the display
  variables so the tests never use your screen; a hand `go test -tags
  webkit,nogui` with DISPLAY set opens a real window for a few seconds.

**Build:** `task build:desktop` → `desktop/bin/karta` with `karta-bridge` and
`desktop/bin/agent-jk` beside it (the product, UI embedded). Linux builds
with `-tags gtk3` (`DESKTOP_TAGS`): Wails v3 defaults to GTK4/WebKitGTK-6.0
and keeps the GTK3/WebKitGTK-4.1 stack (`libgtk-3-dev`,
`libwebkit2gtk-4.1-dev`) behind that tag. **Run:** `./desktop/bin/karta`
(closing the window ends the product; a SIGTERM to the shell does the
same, product first). The window opens centered at 1280×800 logical pixels, with native chrome
and a 960×640 minimum. Smaller work areas cap the launch size and minimum.

Thin means thin: no tray, no menus, no updater, no packaging, no UI of its
own beyond the two pages.

The source installers in `scripts/install-macos.sh` and `scripts/install-windows.ps1` package the window, product and bridge together with pinned native dependencies. Windows resolves the sibling product with its executable suffix, suppresses the child console window, and owns the process tree with a job object and an inherited shutdown pipe.
