# Acceptance — 13-webkit-parity

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`.

- [x] **AC1 — The real engine is tested, here and now.** The parity test
  runs against WebKitGTK on this machine, insisted upon, and passes.

```bash
( task build:agent-jk >/dev/null 2>&1 ) && ( cd desktop && DISPLAY= WAYLAND_DISPLAY= KARTA_WEBKIT_REQUIRED=1 CGO_ENABLED=1 GOWORK=off go test -count=1 -v -tags webkit,nogui -run TestWindowParity ./... >/tmp/parity.log 2>&1 && grep -q '^--- PASS: TestWindowParity' /tmp/parity.log ) && echo "AC1 MET"
```

- [x] **AC2 — And it can fail.** With the planted regression, the test sees
  a tall dialog (and would fail if it could not).

```bash
( task build:agent-jk >/dev/null 2>&1 ) && ( cd desktop && DISPLAY= WAYLAND_DISPLAY= KARTA_WEBKIT_REQUIRED=1 KARTA_PARITY_PLANT=1 CGO_ENABLED=1 GOWORK=off go test -count=1 -v -tags webkit,nogui -run TestWindowParity ./... >/tmp/parity.log 2>&1 && grep -q '^--- PASS: TestWindowParity' /tmp/parity.log ) && echo "AC2 MET"
```

- [x] **AC3 — Chromium holds the same bar.** The Playwright spec for the
  removal card passes in the Chromium project.

```bash
( cd agent-jk/ui && pnpm exec playwright test tests/removal-dialog.spec.ts >/tmp/removal-dialog.log 2>&1 && grep -qE '[0-9]+ passed' /tmp/removal-dialog.log ) && echo "AC3 MET"
```

- [x] **AC4 — The window matches the tab on first run.** It opens
  maximized; the font is declared; it builds and answers `-h` headless.

```bash
grep -q 'Maximise()' desktop/main.go && grep -q "'Noto Sans'" agent-jk/ui/src/shared/styles/tokens.css \
&& ( task build:desktop >/dev/null 2>&1 ) && desktop/bin/karta -h 2>&1 | grep -q -- '-daemon' && echo "AC4 MET"
```

- [x] **AC5 — The record.** The desktop AGENTS.md names the parity test and
  the Taskfile carries its tag; the deltas validate; `task verify` is green
  with the test inside. (Its first form grepped for the word "webkit" and
  passed on `main` — the headers were already mentioned; it now names the
  test and the tag.)

```bash
grep -q 'TestWindowParity' desktop/AGENTS.md && grep -q 'webkit,nogui' Taskfile.yml \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate 13-webkit-parity 2>&1 | grep -q 'is valid' ) \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate --all 2>&1 | grep -q ' 0 failed' ) \
&& ( task verify >/dev/null 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
( task build:agent-jk >/dev/null 2>&1 ) && ( cd desktop && DISPLAY= WAYLAND_DISPLAY= KARTA_WEBKIT_REQUIRED=1 go test -count=1 -v -tags webkit,nogui -run TestWindowParity ./... >/tmp/parity.log 2>&1 && grep -q '^--- PASS: TestWindowParity' /tmp/parity.log ) && \
( cd desktop && DISPLAY= WAYLAND_DISPLAY= KARTA_WEBKIT_REQUIRED=1 KARTA_PARITY_PLANT=1 go test -count=1 -v -tags webkit,nogui -run TestWindowParity ./... >/tmp/parity.log 2>&1 && grep -q '^--- PASS: TestWindowParity' /tmp/parity.log ) && \
( cd agent-jk/ui && pnpm exec playwright test tests/removal-dialog.spec.ts >/tmp/removal-dialog.log 2>&1 && grep -qE '[0-9]+ passed' /tmp/removal-dialog.log ) && \
grep -q 'Maximise()' desktop/main.go && grep -q "'Noto Sans'" agent-jk/ui/src/shared/styles/tokens.css && ( task build:desktop >/dev/null 2>&1 ) && desktop/bin/karta -h 2>&1 | grep -q -- '-daemon' && \
grep -q 'TestWindowParity' desktop/AGENTS.md && grep -q 'webkit,nogui' Taskfile.yml && openspec validate 13-webkit-parity 2>&1 | grep -q 'is valid' && openspec validate --all 2>&1 | grep -q ' 0 failed' && \
( task verify >/dev/null 2>&1 ) && echo "ALL ACS MET"
```

## Verified to FAIL (2026-12-07, `main` @ `87dbab9`, before implementation)

Each AC's block run alone: AC1 and AC2 at the parity test (none exists);
AC3 at the missing spec file; AC4 at `Maximise()`; AC5 — its first form
PASSED on main (a grep too weak to fail) and was tightened to name the test
and the tag, after which it fails at `TestWindowParity` in desktop/AGENTS.md.
The one-shot dies at its first line.

## Operator acceptance (not an AC — it needs the window)

Open a ward session, click the trash icon in the window: the compact card,
"Cancel" ringed, in both the window and a browser tab; the window opens
maximized.

## Amendments (2026-12-07, from the review round — each from running)

- **AC1–AC3 take the test's exit status, then grep the log.** A pipeline
  `go test … | grep -q '^--- PASS'` reports grep's status: `--- PASS` is
  printed before the cleanup functions run, so a cleanup failure — or a hang
  that ended in the timeout panic — still printed `AC1 MET`. The commands now
  write the log and `&&` the test's own status before reading it.
- **AC5's first form** grepped for the word "webkit" and passed on `main`
  (the headers were already mentioned); it names the test and the tag now.
