# Signoff — tui-observe

## 1. What shipped
- **`zbot tui [--session <id>]`** — the terminal view over the same
  contract as the web client, in Bubbletea (the stable trio: bubbletea
  v1.3.10, lipgloss v1.1.0, bubbles v0.21.1): the **session list** (Chat,
  Ward Bots by ward with the warden first, Research — grouped like
  `session.svelte.ts`), the selected session's **thread** (the events
  stream: the recorded events, ONE `── live ──` line at the `replay_done`
  boundary, then the live frames — deduped by id; every contract kind has
  a mark), and a one-line **composer** (the streaming send: deltas stream
  into the pending row, the terminal exchange replaces it in place, a
  typed failure — or a pre-stream 409/404/transport failure — renders
  `✗ code: message`). Keys only: `↑/↓ k/j`, Enter, `Tab/⇧Tab`, `i`, `Esc`,
  `n`, `r`, `q`/Ctrl-C (exit 0).
- **A pure `tea.Model`** (D-T2): every byte arrives as a message, `View`
  reads nothing, all I/O is in `tea.Cmd`s — and **a Cmd never touches the
  Model** (G2: bubbletea runs each Cmd on its own goroutine). `render.go`
  turns frames into lines; `view.go` renders.
- **The seam** (D-T6): `tui.API`, the TUI's own narrow interface, satisfied
  by the CLI's `*genAPI` (a subpackage cannot import package main); rule
  5.5b holds — the subpackage imports `internal/apiclient` (+ `sse`) and
  the trio only; `internal/apiconformance` in `_test.go` only.
- **One more contract gap recorded, not hand-rolled**: `GET
  /api/chat/default-model` is not in the contract (the web client
  hand-rolls it); the TUI uses the catalog's first model — the manifest
  carries `chat.default-model` (3 gaps now).
- Tests: 5 unit tests with a fake API (no terminal, no program, the Cmds
  never run — covering the grouping, the boundary + dedupe, the composer
  (stream, settle in place, the typed and pre-stream failures, the
  sending guard, no leak into another thread), the focus ring, new
  research, quit, `--session`, the marks, the payload shape, repeated
  deltas, the trim's pending correction, the rune cut) + the opt-in
  conformance test against the throwaway daemon (the control frame with
  count 0 → `live`; the streaming send's typed provider failure inline).

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 0 P0 / 3 P1 / 5 P2 → fixed (the model source — a contract gap;
  the missing `tui/AGENTS.md`; the spec's "no visible seam" vs the
  marker).
- G2 (implementation): 0 P0 / 4 P1 / 11 P2 → fixed (the Cmd/Model data
  race; composer frames without a session; the no-op `pending`
  correction; a stale docs line; and the P2s — incl. the tests' never-run
  program whose `Send` blocks forever).
- Post-G2, run for real: the package's `TestMain` had exited 0 without the
  opt-in — `go test` ran ZERO tui tests. Fixed (the opt-in gates only the
  daemon test); the running tests caught the settle's row order.

## 3. Verification
- `task verify` exit 0 (after the last edit): gates OK (5.5b, the 500-LOC
  budget — `model.go` split into `render.go`), codegen zero drift, lint 0,
  `go test -race ./...` green, budget 31.0 s warm (of 32; `mcpclient`
  ≈ 5.3 s is the heavy package), the conformance suite incl.
  `cmd/zbot/tui` 8.9 s, svelte-check 0 errors, Playwright 179, the
  frontend build.
- Smoke against the dev daemon through a pty: the live roster, `· live`,
  the composer's catalog model and a live frame rendered; a piped `q` does
  not reach a pty (interactive quit needs a real terminal).

## 4. Deferred (next slices)
- A multi-line draft (a newline key); reconnect on a dropped events stream
  (`stream ended` is shown; `r` re-opens); the thread's scrollback beyond
  the last 500 lines; analysis arbitration across reconnects (the stream
  is the truth in this slice — D-T3).
- The `chat.default-model` gap: add the endpoint to the contract and route
  the web client through the generated client.
