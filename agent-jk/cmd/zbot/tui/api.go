// Package tui is `zbot tui`: the terminal view over the same contract as
// the web client (tui-observe). A PURE tea.Model driven by messages —
// every byte arrives as a message (SSE frames, API results, keys) and
// View renders state and reads nothing. The data plane is this narrow
// interface, satisfied by the CLI's generated-client wrapper (a
// subpackage cannot import package main); rule 5.5b holds by
// construction: apiclient, its sse decoder, the charmbracelet trio.
package tui

import (
	"context"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

// API is what the TUI needs from the daemon — the CLI's seam, narrowed.
type API interface {
	Address() string
	ListSessions(ctx context.Context) (*c.SessionList, error)
	CreateSession(ctx context.Context, title *string) (*c.Session, error)
	FirstModel(ctx context.Context) (string, error)
	// StreamChat sends through the streaming endpoint and decodes its frames
	// (chat deltas, the terminal exchange); cancel closes the body.
	StreamChat(ctx context.Context, model, sessionID, text string) (<-chan sse.Frame, <-chan error, func(), error)
	// Stream opens the session's events stream; the replay, one replay_done
	// control frame, then live; cancel closes the body.
	Stream(ctx context.Context, id string) (<-chan sse.Frame, <-chan error, func(), error)
}

// Opts configures the program.
type Opts struct {
	// Session opens straight into a thread (zbot tui --session <id>).
	Session string
}
