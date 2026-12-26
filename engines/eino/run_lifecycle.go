package eino

import (
	"context"
	"fmt"

	"zbot/zh/domain"
)

// Cancel stops a session's active run.
func (a *Adapter) Cancel(_ context.Context, sessionID string) error {
	a.mu.Lock()
	cancel, ok := a.cancels[sessionID]
	a.mu.Unlock()
	if ok {
		cancel()
	}
	return nil // idempotent on idle sessions
}

// Resume is not yet implemented (typed not-yet).
func (a *Adapter) Resume(_ context.Context, _ string, _ domain.UserInput) (<-chan domain.TimelineEvent, error) {
	return nil, fmt.Errorf("engine: resume not yet implemented")
}
