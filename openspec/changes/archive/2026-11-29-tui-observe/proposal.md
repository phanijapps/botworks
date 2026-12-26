# Proposal

## Why

The architecture brief names the terminal client's shape — "Bubbletea +
Lipgloss + Cobra (`backend/cmd/zbot`): interactive terminal UI connecting
to `zbotd` over the same local HTTP/SSE API" — and the product context
says the TUI's job is to **observe and steer** runs. The CLI so far is
one-shot commands: `watch` streams a session but cannot act; `show`
prints a tail; nothing lists sessions and lets you pick one; nothing
sends. The operator confirmed the stack (2026-11-29: "I wish the tui is
bubbletea"). The contract work of the last three changes made this the
right moment: the replay boundary is on the wire, the events endpoint
answers a typed 404, the warden is a field, the transcript tail is one
request, failures are typed.

## What Changes

- **`zbot tui [--address URL] [--session <id>]`** — a Bubbletea program
  (the stable trio: bubbletea v1, lipgloss v1, bubbles v0.21) with three
  panes: the **session list** (the roster grouped like the sidebar —
  Chat, Ward Bots with their sessions, Research — navigable), the
  **thread** (the selected session's live timeline through the events
  stream: replay, the `replay_done` boundary, then live — rendered by
  kind: agent steps, tool calls with outcome, delegation cards collapsed,
  hook decisions, compaction, the analysis chip, ward events; chat deltas
  stream inline), and the **composer** (a textarea; Enter sends through
  the streaming endpoint and the answer streams into the thread; typed
  failures render inline). Keys only: ↑/↓ · j/k, Enter, Tab cycles the
  focus, `i` the composer, Esc back, `n` new research, `r` refresh, `q`.
- **A pure model** (`cmd/zbot/tui/model.go` — `tea.Model`): every byte
  arrives as a message (SSE frames, API results, keys); `View` renders
  state and reads nothing. The data plane is the CLI's `API` seam +
  `internal/apiclient/sse` — the TUI is a third view over the same
  contract as the web client (the parity the conformance suite protects).
- **Tests**: the model driven by messages with a fake API (frames, keys)
  asserting state and the rendered view; the opt-in conformance test runs
  the model against the throwaway daemon's real stream (replay →
  `replay_done` → live) without a terminal.
- **Out of scope** (later slices): mouse; themes beyond Lipgloss's
  adaptive colours; multiple sessions side by side; ward/hosting views;
  settings; the analysis-chip arbitration against `SessionState` (the
  TUI takes the stream as the truth: the last terminal decision stands,
  documented).

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `cli`: a new requirement — the TUI observes and steers (list/select,
  the thread replays then live, the composer streams the answer,
  keyboard-only, quit).

## Impact

`backend/cmd/zbot/tui/` (new; under the cmd's own subtree — rule 5.5b:
imports `internal/apiclient` + `sse` + the charmbracelet trio only);
`cmd/zbot/root.go` (the `tui` command); `go.mod` (+bubbletea, lipgloss,
bubbles — external); docs (`cli.md`, `cmd/zbot/AGENTS.md`). No contract
change. Final gate: `task verify` (stack stopped); zbot-reviewer.
