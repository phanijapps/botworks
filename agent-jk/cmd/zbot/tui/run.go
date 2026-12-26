package tui

import (
	"context"

	"github.com/charmbracelet/bubbletea"
)

// Run drives the model until the user quits; the context is cancelled on
// exit so every stream reader's body is closed (sse.Stream's contract).
func Run(ctx context.Context, m *Model) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m.ctx = ctx
	p := tea.NewProgram(m, tea.WithAltScreen())
	m.p = p
	_, err := p.Run()
	// The event loop ran on this goroutine and has returned: the model is
	// ours again. Close the open body (sse.Stream's contract).
	if m.streamCancel != nil {
		m.streamCancel()
	}
	return err
}
