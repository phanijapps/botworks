# Findings — tui-observe

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-29)

Reviewed while the implementation was landing. No P0. Three P1, five P2;
all fixed in the plan or the code.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | D-T4's model source — `GET /api/chat/default-model` — is NOT in the contract (the web client hand-rolls it, `client.ts:1213`); "no contract change" could not hold | **Fixed**: the TUI takes the catalog's first enabled `provider/id` from the generated `ListModels`; the hand-rolled endpoint is recorded as the parity gap `chat.default-model` in the manifest |
| 2 | P1 | Rule 5.2 requires `cmd/zbot/tui/AGENTS.md`; the tasks never created it | **Fixed**: the file exists (responsibility, the seam rule, the test rule) |
| 3 | P1 | The spec ("the replay boundary passes without a visible seam") contradicted the design's `── live ──` marker (and the code) | **Fixed**: the spec says "marked once" — in a terminal's long scrollback the boundary is worth a line; the web client, with a bounded view, shows none |
| 4 | P2 | Enter semantics / discoverability / "textarea" | Taken: Enter sends from a one-line draft (multi-line is a later slice); the help line names `i compose`; the docs say so |
| 5 | P2 | Two kinds fell to "unknown" (`chitta_tool_invoked`) | Fixed: `◈` |
| 6 | P2 | Pre-stream typed failures (409 busy / 400 / 404) were not in D-T4 | Fixed: `StreamChat` surfaces them as the send's own typed error → the same `✗` line |
| 7 | P2 | Task 2.2's "502 typed failure" misdescribed the streaming path (a 200 stream whose terminal exchange carries `error`; the fixture has no live producer) | Fixed: the test asserts the exchange's typed error |
| 8 | P2 | go.mod vs the tree; the new-research flow; the exit code | Fixed: the trio committed; `n` selects then re-lists; q and Ctrl-C exit 0 (documented) |

## Implementation notes (apply, 2026-11-29 — operator: "go finish the queues" / "I wish the tui is bubbletea")

- The stable trio: bubbletea v1.3.10, lipgloss v1.1.0 (bubbles pulled
  transitively by lipgloss). `go mod tidy` dropped them once when nothing
  imported them yet — re-added after the package existed.
- The mark column: "▸" is three BYTES and one rune — a byte-based pad cut it
  in half and the view never matched the tests. Marks are 1–2 runes + a
  space (runes).
- The SSE event name IS the kind for timeline frames; a chat delta's data
  `kind` is its sub-kind (reasoning | content) — keying on the data's kind
  sent deltas to the default branch.
- The focus cycle is a 3-way ring (list → thread → composer); `i` is a
  shortcut into the composer.
- `KeyRunes` can carry several runes ("hi") — a `len(k) == 1` check
  dropped them; typed text is appended from `msg.Runes`.
- A subpackage cannot import package main: the TUI's own `API` interface
  is satisfied by `*genAPI` and passed through `tui.New` — the CLI's
  `apiProvider` pattern (D-T6).
- Smoke against the dev daemon through a pty: the roster, `· live`, the
  composer's catalog model and a live frame rendered; a piped `q` does not
  reach a pty (interactive quit needs a real terminal); no process left.

Verified: 4 unit tests + the opt-in conformance test under `-race` (the
control frame count 0 on a fresh session; the streaming send's typed
failure inline); lint 0; gates OK (5.5b: the subpackage within the
allow-list).

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-29)

No P0. Four P1, eleven P2 — all fixed (the P2s that were "claims without
a test" became tests).

| # | Sev | Finding (evidence) | Fix |
|---|---|---|---|
| 1 | P1 | `trim()`'s `pending` correction subtracted `len(m.lines) - maxLines` AFTER the slice — always 0 | `drop` is computed before the slice and subtracted; a test drives a trim under a pending draft |
| 2 | P1 | **Data race**: the Cmds read/wrote `Model` fields (`m.selected`, `m.model`, `m.streamCancel`) from the Cmd goroutine while `Update` writes them | The Cmds close over values copied by `Update`; the stream's cancel returns as `streamStartedMsg` and `Update` records it; `run.go` reads it only after the event loop returned. Documented in D-T2 and `tui/AGENTS.md` |
| 3 | P1 | Composer frames carried no session id: a send that outlived a move to another thread rendered there | `sendFramesMsg`/`sendDoneMsg` carry `session`; `Update` renders only while that thread is open (the `sending` flag still clears) — tested |
| 4 | P1 | `cli.md:133` still said "Not yet: the Bubbletea TUI." under the new section | Removed; the Commands table gained the `zbot tui` row |
| 5 | P2 | The tests built `tea.NewProgram` and claimed "Send is a no-op error" — on a never-run program `Send` blocks forever (the goroutines leaked; `-race` passing was not evidence) | No program in tests; the Cmds are never run there; the conformance test pumps the frames by hand |
| 6 | P2 | Id-less `chat_delta` frames deduped identical consecutive fragments | Only timeline frames (with ids) are deduped; the chat kinds are handled before `seen` — tested |
| 7 | P2 | `StreamChat` lacked `Stream`'s Content-Type guard | Copied |
| 8 | P2 | The "warden first" loop reversed the rest and misplaced the warden for ≥3 sessions per ward | One stable swap with index 0 — tested `[a, W, b] → [W, a, b]` |
| 9 | P2 | `tool_call`: stored frames carry `tool_call.tool` (the contract's payload), replayed ones only text | Both shapes render `⚙ <tool>`; the bare kind otherwise — tested with the payload shape |
| 10 | P2 | `finishAssistant` truncated everything after `pending`; a multi-row delta broke `View`'s row budget | Only the draft row is removed (a live frame after it stays — tested); delta text is flattened to one row |
| 11 | P2 | No deadline on the chat stream; stale `· live` after the events stream ended | A 10-minute deadline per send (the cancel surfaces as the send's error); `done` clears `live` — tested |
| 12 | P2 | Claims without a test: pre-stream failure, `streamErrMsg`, the sending guard, `--session`, `◈`, Ctrl-C | `TestComposerSendsAndStreams` + `TestMarksPathsAndTrim` cover each |
| 13 | P2 | Docs drift: the Commands table, D-T2 (`keyMsg`, the CLI's fake), D-T4 (default-model as primary), D-T5 ("→ a frame"), "bubbletea only" | All aligned with the code |
| 14 | P2 | `firstLine` sliced bytes at 400 | Runes — tested |

Verified after the fold-in: 5 unit tests + the conformance test under
`-race`; lint 0; gates OK; `task verify` exit 0.
