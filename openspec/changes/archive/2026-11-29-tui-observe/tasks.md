# Tasks

## 0. Decisions (operator) — D-T1–D-T6 in design.md

- [x] 0.1 Decided (operator, 2026-11-29: "go finish the queues" / "I wish
  the tui is bubbletea"): D-T1–D-T6 AS RECOMMENDED (the stable trio:
  bubbletea v1.3.10, lipgloss v1.1.0, bubbles v0.21.1).

## 1. The model

- [x] 1.1 `cmd/zbot/tui/{api.go (the narrow seam), messages.go, model.go,
  commands.go, run.go, view.go}`: the three panes, the focus cycle, the
  roster grouping, the thread (replay → boundary → live; dedupe by id; the
  kinds' rendering incl. chitta_tool_invoked), the composer (send +
  stream + the typed failure, pre-stream failures too), new research
  (select, then re-list), refresh, quit (q and Ctrl-C exit 0). The trio
  in go.mod/go.sum. Verify: `go vet`; the gates (5.5b: imports within the
  allow-list).

## 2. Tests

- [x] 2.1 `tui/model_test.go` with a fake API: roster grouping and
  selection; replay → `replay_done` → live; a seam repeat renders once;
  the composer's send streams deltas, the exchange settles the line, a
  typed failure renders inline; the focus cycle; new research selects; quit.
  Verify: `go test ./cmd/zbot/tui/` (4 tests).
- [x] 2.2 The opt-in conformance test: the model against the throwaway
  daemon (select → the control frame, count 0 → live; the composer on the
  fresh session → the streaming path's terminal exchange carrying the
  typed provider error, inline — the fixture has no provider and no live
  producer). Verify: `ZBOT_CONFORMANCE=1 go test -race ./cmd/zbot/tui/`.

## 3. Wiring and docs

- [x] 3.1 `cmd/zbot/root.go`: `zbot tui [--address] [--session]` → `tui.New(api,
  opts)` → `tea.NewProgram(...).Run()`; Ctrl-C quits cleanly (the stream
  cancelled). Verify: `zbot tui --help`; a manual smoke against the dev
  daemon (a screenshot-style note in findings).
- [x] 3.2 `docs/development/cli.md` (the TUI section: keys, panes, the
  one-line draft, q/Ctrl-C exit 0); `cmd/zbot/AGENTS.md` (the TUI
  entrypoint); `cmd/zbot/tui/AGENTS.md` (rule 5.2). Verify: no stale claim.

## 4. Final gate (integration only)

- [x] 4.1 `task lint:backend`, `task gates:backend`, zbot-reviewer (sol);
  every P0/P1 fixed, P2s dispositioned in findings.md.
- [x] 4.2 `task verify` with the dev stack stopped (restart after). Verify:
  green, or the exception in signoff.md.

## Workflow follow-up

- `openspec archive tui-observe -y`; audit `cli`; `openspec validate
  --specs`. Update `docs/SESSION-HANDOFF.md`. Stage explicitly; push only
  when the operator says.
