# Proposal

## Why

The Karta window (Wails v3.1.0 over WebKitGTK 2.52) and the browser tab
(Chromium) render the same UI differently, and nothing checked it. The
operator noticed it first on the removal dialog: in the window, "Clear this
conversation?" / "Delete this session?" was a full-height sheet with two
257 px buttons; in the tab, the compact card the design intends.

Measured in the real engine (a small WebKitGTK driver on a framebuffer, the
same dialog in both engines): a modal `<dialog>` that is itself
`display: grid`, under the UA's `inset-block: 0`, sizes its rows to the
viewport's height in WebKitGTK — every height keyword is ignored
(`max-content`, `fit-content`, `min-content` → 866 px); `align-content:
start` gives the content's height (166 px for the isolation matrix's
synthetic dialog; 207 for the real card); Chromium content-sizes the rows. The fix
was one declaration (`87dbab9`, live). Two things it exposed are still open:

1. **The window's engine is in no test.** The UI's Playwright suite runs
   Chromium only; Playwright's own WebKit build cannot run on this machine
   (it needs another distribution's ICU). The engine the operator uses
   every day has never been driven by a check.
2. **One deliberate difference remains**: after a pointer click, WebKitGTK
   treats the dialog's auto-focus on "Cancel" as keyboard-visible and draws
   the app's focus ring; Chromium hides it. The app's CSS is the same; the
   engines' `:focus-visible` heuristics differ.

And two smaller parity gaps: the window opens at 1440×900 while the tab is
maximized, so the responsive layout differs; and the font stack ends in the
generic `sans-serif`, so each engine picks its own system face (Noto Sans
for both here — but by coincidence, not by declaration).

## What Changes

1. **A parity test against the real engine.** `desktop/webkitprobe` — a cgo
   wrapper over the system `webkit2gtk-4.1` (build tag `webkit`, so nothing
   else in the tree needs the headers) — loads a URL, runs JavaScript,
   returns its result and a snapshot. `TestWindowParity` (tag `webkit`)
   starts Xvfb itself when no display exists, starts the REAL product
   through the sidecar in a throwaway home, opens the UI in the real
   engine, clicks the removal button and asserts the dialog's shape (under
   400 px tall, centered) and the default button's ring. It carries its own
   falsification: `KARTA_PARITY_PLANT=1` stretches the dialog on purpose and
   asserts the check SEES it — a parity test that cannot fail is a silent
   pass. `task test:desktop` runs it wherever Xvfb or a display exists and
   says so where neither does; the hygiene lint row lints the tag.
2. **The Chromium side holds the same bar**: `tests/removal-dialog.spec.ts`
   asserts the card's shape and the ring in Playwright's Chromium project.
3. **The ring is a decision, not a heuristic**: the removal card's default
   action carries the app's focus ring whenever it is focused (`.cancel:focus`),
   in both engines — the alertdialog pattern (focus the least destructive
   action, and show where focus is).
4. **The window opens maximized** (`window.Maximise()`; the minimum stays
   1024×700), so the layout matches the tab's on first run.
5. **The font is declared**: `'Noto Sans'` before the generic in
   `--ds-font-sans` — the face both engines resolve to on Linux today, now
   by declaration; elsewhere the earlier entries win.

Out of scope, with the reason: remembering the window size across runs —
the preferences document has a daemon-side write-order protocol (`epoch`/`seq`)
that a shell writing into it would have to join; that is its own change.

## Impact

- `desktop/webkitprobe` (+ cgo, tag `webkit`), `desktop/window_webkit_test.go`
  (tag `webkit`), `Taskfile.yml` (`test:desktop`, the lint tags),
  `agent-jk/ui/src/app/App.svelte` (the ring), `tokens.css` (the font),
  `desktop/main.go` (maximized), `tests/removal-dialog.spec.ts`, docs and
  two spec deltas. No contract change. The rule-6.5 closure is unchanged
  (the test imports no `zbot/` package beyond the module's own).
- Prerequisite for the parity test: `Xvfb` or a display, and the webkit
  headers the window already needs.
