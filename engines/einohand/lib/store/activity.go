package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Activity is the daemon's use right now — what the dream's idle gate asks.
// Running counts executions still marked running; LastMessageAt is when the
// newest message was written (NoMessages: the store holds none).
type Activity struct {
	Running       int
	LastMessageAt time.Time
	NoMessages    bool
}

// Activity reads the two facts in one read-only snapshot. A run in progress or
// a message a minute ago means the person is at work: a dream waits.
func (s *Store) Activity(ctx context.Context) (Activity, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Activity{}, fmt.Errorf("store: activity: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // snapshot cleanup
	var a Activity
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM executions WHERE status = 'running'`).Scan(&a.Running); err != nil {
		return Activity{}, fmt.Errorf("store: activity: running: %w", err)
	}
	var newest *string
	if err := tx.QueryRowContext(ctx, `SELECT max(created_at) FROM messages`).Scan(&newest); err != nil {
		return Activity{}, fmt.Errorf("store: activity: last message: %w", err)
	}
	if newest == nil {
		a.NoMessages = true
		return a, nil
	}
	a.LastMessageAt, _ = time.Parse(time.RFC3339Nano, *newest)
	return a, nil
}
