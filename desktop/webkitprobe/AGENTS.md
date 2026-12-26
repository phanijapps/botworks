# webkitprobe — the window's engine, driven

A cgo wrapper over the system `webkit2gtk-4.1` — the engine the Karta window
runs (Wails v3 on Linux builds against it) — so a test can do to it what
Playwright does to Chromium: open a page, evaluate JavaScript, take a
snapshot. It exists because the UI's Playwright suite runs Chromium only, and
the engine the operator uses every day was in no test (13: the removal dialog
rendered as a full-height sheet in the window and nothing noticed).

- `probe.go` (build tag `webkit`, so nothing else in the tree needs the webkit
  headers): `New` starts GTK on one locked OS thread (once per process) and
  runs its main loop there; `Load`, `Eval`, `Snapshot` and `Close` are
  marshalled onto that thread with `g_main_context_invoke`; results come back
  over channels from C callbacks GTK makes on that thread. `Quit` stops the
  loop and waits — call it before taking the display away (killing the X
  server under a live GTK connection is a fatal I/O error).
- Its one caller: `TestWindowParity` in `desktop/` (tag `webkit`), which
  starts Xvfb when there is no display, starts the REAL product through the
  sidecar, opens the UI, clicks the removal button and asserts the card's
  shape and ring; `KARTA_PARITY_PLANT=1` plants the regression and asserts the
  check sees it.

Boundaries: cgo + the system library only; no `zbot/` imports. The mutex that
guards the invoke registry also owns the id counter — a `nextID()` under that
lock deadlocked the first cut.
