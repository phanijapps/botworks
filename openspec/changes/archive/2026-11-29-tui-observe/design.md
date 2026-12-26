# Design

> Planning artifact. Decisions D-T1–D-T6 are RECOMMENDED and TAKEN as
> recommended (operator, 2026-11-29: "go finish the queues" + "I wish the
> tui is bubbletea").

## Context (measured — file:line)

The CLI's `API` seam (`cmd/zbot/api.go`: `Health`, `ListSessions`,
`GetSessionState`, `SyncChatMessages`/`SyncChatTail`, `GetUiPreferences`,
`Shutdown`, `Stream(ctx, id)` → `sse.Frame`s with an `errs` channel);
`Stream` checks status/content type before decoding (the events endpoint's
typed 404 since contract-parity). The events stream: replay, then ONE
`replay_done` control frame (`events_handlers.go:60`), then live; the
seam may repeat a frame — clients dedupe by id (the stated obligation).
The streaming send is `POST /api/chat/send` (`StreamChatMessage`, body
`{model, session_id, text}`) — `event: chat_delta` (`{kind: reasoning |
content, text}`) and a terminal `chat_exchange` carrying `error` on
failure (web-replay-parity's suite scenario decodes it with the same
`sse.Stream`). The roster: `ListSessions` returns `SessionSummary{id,
type, ward, is_warden, status, title, run, updated_at}`; the web sidebar
groups it as Chat (`id == "default"`), Ward Bots (by `ward`, the warden
first — `session.svelte.ts:69–101`), Research (the rest). `GET
/api/chat/default-model` is NOT in the contract (the web client hand-rolls
it — `client.ts:1213`, a parity gap recorded in the manifest); the TUI takes
the catalog's first enabled `provider/id` from `GET /api/models` (the
generated `ListModels`) and records the gap. The
charmbracelet trio resolves from the proxy (bubbletea v1.3.10, lipgloss
v1.1.0, bubbles v0.21.1); the backend builds with them.

## Goals / Non-Goals

**Goals:** observe (list → thread: replay + live) and steer (send) with the
keyboard alone; the TUI as a third view over the same contract — a pure
model driven by messages, unit-testable without a terminal; rule 5.5b
held by construction. **Non-Goals:** mouse; custom themes; multi-session
layouts; ward/settings views; snapshot arbitration of the analysis chip.

## Decisions — taken as recommended

- **D-T1 Scope: three panes, keys only.** The session list (Chat / Ward
  Bots (the warden first, then sessions) / Research; `→` collapsed research
  shells grouped under their ward when the ward field is set; the running
  indicator a static `●`), the thread, the composer. Keys: ↑/↓ j/k move;
  Enter selects / (in the composer) sends; Tab/⇧Tab cycle the focus
  (list → thread → composer); `i` focuses the composer; Esc leaves the
  composer (draft kept) / back to the list; `n` new research; `r` refresh
  the roster; `q` / Ctrl-C quit. `--session <id>` opens straight into a
  thread.
- **D-T2 The model is pure; data arrives as messages.** `tui/model.go`
  implements `tea.Model` (`Init`, `Update`, `View`); `tui/messages.go`
  defines the messages (`rosterMsg`, `streamStartedMsg`, `framesMsg` (a
  batch), `streamErrMsg`, `sendFramesMsg`, `sendDoneMsg`, `modelMsg`,
  `createdMsg`); `tui/view.go` renders with Lipgloss. The program's only
  I/O is in `tui/commands.go` (tea.Cmds that call the API seam and the SSE
  stream and return messages). **A Cmd never touches the Model**: bubbletea
  runs every Cmd on its own goroutine, so `Update` copies the values a Cmd
  needs (the ctx, the program, the ids) into it; the stream's cancel comes
  back as `streamStartedMsg` and `Update` records it (G2: the first draft
  read `m.selected`/`m.model` from the Cmd goroutine — a race). Every
  stream message names its session; `Update` renders it only while that
  thread is open, so a send that outlives a move to another thread ends
  silently. The `API` interface is the TUI's own (`tui/api.go`), satisfied
  by the CLI's `*genAPI` and by the tests' fakes — `tui.fakeAPI` drives the
  unit tests; `tui.realAPI` (the generated client + `sse`, what `genAPI`
  does; package main is unreachable from a subpackage) drives the
  conformance test against the throwaway daemon.
- **D-T3 The thread is the stream.** On select: `Stream(ctx, id)` in a
  goroutine; frames batched (≤ 32 frames or 40 ms) into `framesMsg`s; the
  `replay_done` control frame sets `live = true` and renders ONE dim
  `── live ──` line — in a terminal's long scrollback the boundary is worth
  a line (the spec's "marked once"; the web client, with a bounded view,
  shows none); frames dedupe by id (a bounded set, 4096); rendering by kind —
  agent_step: the text; tool_call: `⚙ <tool>` + the output's first line
  (or the error); delegation/delegation_started/completed: `↳ <agent>:
  <task>` (collapsed; a later slice expands); hook_decision: `! hook decision`; chitta_tool_invoked: `◈`; compaction_triggered: `✂ compacted`; analysis_*: one
  chip line (status + primary intent); ward_entered/created: `📁 …`;
  chat_delta (from the composer's own send): appended to the in-progress
  assistant message; unknown kinds: the kind + text. The analysis chip
  shows the LAST terminal decision in stream order — the stream is the
  truth in slice 1 (a reconnect replays; the last stands; no
  `SessionState` arbitration — documented).
- **D-T4 The composer streams.** Enter in the composer with a non-empty
  draft: `StreamChatMessage` (raw client + `sse.Stream`) as a tea.Cmd; the
  user row renders at once (`you ▸ …`); `chat_delta` frames append
  (reasoning dim, content normal); the terminal `chat_exchange` with
  `error` renders `✗ <code>: <message>` (typed `ProviderError`); without
  `error`, the exchange's assistant/tool rows replace the streamed draft (the
  durable truth). A failure BEFORE any frame — a 409 (the session is busy),
  a 400, a 404, a transport error — is the typed/transport error of the
  send itself and renders the same `✗` line. The draft is one line: Enter
  sends (a multi-line draft is a later slice); typing is discovered from
  the help line (`i compose`). The model id: the first `GET /api/models`
  entry at start (none → the composer is disabled with "no model"; the
  web picker's `GET /api/chat/default-model` is not in the contract — see
  Context). One send is bounded by a 10-minute deadline (the cancel
  surfaces as the send's error); Enter and typing are ignored while
  sending. New research: `POST /api/sessions` → the new session selected
  at once, the roster re-listed after.
- **D-T5 Tests without a terminal.** `tui/model_test.go` drives the model
  with messages: `tui.fakeAPI` and literal `sse.Frame`s (incl. the
  control frame and a seam repeat); asserts the state (focus, selection,
  dedupe, the live flag, `sending`) and the rendered `View()`
  (strings.Contains — the ward grouping, the marks, the failure line).
  The Cmds are never run — no `tea.NewProgram` in tests (no terminal; a
  `Send` to a never-run program would block forever). The opt-in
  conformance test (`tui.realAPI`): a created session → the control frame
  (count 0) → `live`; the composer on it → the streaming path's terminal
  exchange carrying the typed provider error, inline (the fixture has no
  provider, hence no live frame producer); the frames are pumped by hand.
- **D-T6 Rule 5.5b by construction.** `cmd/zbot/tui/` is under the cmd's
  own subtree; it imports `zbot/backend/internal/apiclient`,
  `…/apiclient/sse`, the CLI's own `cmd/zbot` package? NO — the TUI must
  not import `cmd/zbot` (the root package) if that creates a cycle: the
  `API` interface lives in `cmd/zbot` (package main) — a subpackage cannot
  import package main. So the seam moves: the TUI defines its own narrow
  `api` interface (satisfied by `*genAPI`'s methods) and `cmd/zbot` passes
  `a API` into `tui.New(a, opts)`. Imports stay within the allow-list.

## Risks / Trade-offs

1. **[A large program in one change]** → the model is pure and the view is
   a function; the panes are three small files; nothing else.
2. **[The stream goroutine outliving the program]** → the stream runs on
   the command's context; `q` cancels it before exit (the `sse.Stream`
   contract: the caller closes the body).
3. **[A long replay flooding the terminal]** → frames batch; the thread
   keeps the last 500 rendered lines (a later slice pages back through
   `before_seq`/the transcript).
4. **[Terminal width/height]** → Lipgloss wraps; a minimum 80×24 assumed;
   smaller widths truncate, never crash.
5. **[The analysis chip without arbitration]** → documented (D-T3).

## Migration Plan

Additive; a new subcommand and package; three external deps. Rollback =
revert. Later slices add mouse, expansion, multi-session.
