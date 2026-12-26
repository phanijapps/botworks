package store

import (
	"context"
	"fmt"
	"time"
)

// AppendSteering saves a delivered batch together. If any row cannot be
// written, none of the batch may be presented to a model as delivered.
func (s *Store) AppendSteering(ctx context.Context, messages []Message) error {
	if len(messages) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save steering: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup after commit or failure
	first := messages[0]
	for _, m := range messages {
		if m.ID == "" || m.SessionID == "" || m.ExecutionID == "" || m.Role != "user" || m.SessionID != first.SessionID || m.ExecutionID != first.ExecutionID {
			return fmt.Errorf("store: invalid steering batch")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO messages
			(id, session_id, execution_id, seq, role, agent, content, created_at)
			VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM messages WHERE session_id = ?), ?, ?, ?, ?)`,
			m.ID, m.SessionID, m.ExecutionID, m.SessionID, m.Role, m.Agent, m.Content, fmtTime(time.Now().UTC()))
		if err != nil {
			return fmt.Errorf("store: save steering: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save steering: %w", err)
	}
	return nil
}
