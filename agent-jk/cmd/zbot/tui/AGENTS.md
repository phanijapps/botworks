# tui (cmd/zbot/tui)

`zbot tui` — the terminal view over the same contract as the web client
(tui-observe): a session list, the selected session's live thread, and a
composer that sends through the streaming endpoint. Bubbletea (the stable
trio: bubbletea v1, lipgloss v1, bubbles — pulled transitively).

- **Boundaries** (rule 5.5b, gated): this package imports ONLY
  `zbot/daemon/apiclient` (+ its `sse` decoder) and the charmbracelet modules —
  never another `internal/` package, never package `main` (a subpackage
  cannot; the CLI passes its `*genAPI` through the narrow `API` interface
  in `api.go`). Tests may import `daemon/apiconformance` (`_test.go`
  only: the opt-in run against the throwaway daemon).
- **The model is pure** (`model.go`): `Update` consumes messages
  (`messages.go`) — SSE frames, API results, keys — and `View` (`view.go`)
  renders state and reads nothing. `render.go` turns frames into thread
  lines (every contract kind has a mark; `replay_done` marks the boundary
  once; the composer's pending line and its settle). All I/O lives in `commands.go` (tea.Cmds
  that call the seam and the streams; the stream readers batch frames and
  `Send` them through the program `run.go` sets). **A Cmd never touches the
  Model** — bubbletea runs each Cmd on its own goroutine, so `Update`
  copies the values it needs into it, and a stream's cancel comes back as
  `streamStartedMsg`. Every stream message names its session (a send that
  outlives a move to another thread ends silently). No `tea.NewProgram` in
  unit tests and the Cmds are never run there: `Update`/`View` are driven
  directly (a `Send` to a never-run program blocks forever).
- **Entrypoints**: `New(api, opts)` builds the model; `Run(ctx, m)` drives
  it (alt screen; the context is cancelled on exit so every stream body is
  closed — `sse.Stream`'s contract); `tui.Opts{Session}` opens a thread
  directly.
- **What it renders** (D-T3): every contract kind with a mark; the
  `replay_done` control frame marks the boundary once (`── live ──`);
  frames dedupe by id (the stated seam obligation). The analysis chip shows
  the LAST terminal decision in stream order — the stream is the truth in
  this slice. The composer's default model is the catalog's first entry
  (the web picker's last-used endpoint is not in the contract —
  `chat.default-model` in the manifest).
