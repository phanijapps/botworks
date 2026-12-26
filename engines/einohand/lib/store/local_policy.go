package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// DistillationMessages reads taint and transcript in one SQLite snapshot, so
// a newly restricted session cannot race its private messages into a reader.
func (s *Store) DistillationMessages(ctx context.Context, sessionID string, limit int) ([]Message, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("store: distillation snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // snapshot cleanup
	var tainted int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM session_local_policy WHERE session_id = ?) OR EXISTS(SELECT 1 FROM session_distillation_exclusions WHERE session_id = ?)`, sessionID, sessionID).Scan(&tainted); err != nil {
		return nil, err
	}
	if tainted != 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, session_id, execution_id, seq, role, content, COALESCE(agent, ''),
		COALESCE(reasoning, ''), COALESCE(tool_calls, ''), COALESCE(tool_call_id, ''), COALESCE(tool_name, ''),
		COALESCE(provider, ''), COALESCE(model, ''), prompt_tokens, completion_tokens, reasoning_tokens, cached_tokens, COALESCE(skills, ''), created_at, COALESCE(surface, ''), attachment_meta, submission_id, COALESCE(response_replay, '')
		FROM messages WHERE session_id = ? ORDER BY seq LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

const localPolicySQL = `
CREATE TABLE IF NOT EXISTS session_local_policy (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS session_distillation_exclusions (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE
);`

// ExcludeSessionFromDistillation prevents opt-out messages from entering later distillation.
// Distillation consumes a full transcript, so a mixed session stays excluded until cleared.
func (s *Store) ExcludeSessionFromDistillation(sessionID string) error {
	return excludeSessionFromDistillation(s.db, sessionID)
}

func excludeSessionFromDistillation(db schemaExecutor, sessionID string) error {
	_, err := db.Exec(`INSERT OR IGNORE INTO session_distillation_exclusions(session_id) VALUES (?)`, sessionID)
	return err
}

// MarkSessionLocalOnly persists a restriction until this session is cleared.
func (s *Store) MarkSessionLocalOnly(sessionID string) error {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO session_local_policy(session_id) SELECT id FROM sessions WHERE id = ?`, sessionID)
	if err != nil {
		return fmt.Errorf("store: mark local-only session: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: check local-only session: %w", err)
	}
	if n == 0 {
		var found int
		if err := s.db.QueryRow(`SELECT 1 FROM session_local_policy WHERE session_id = ?`, sessionID).Scan(&found); err != nil {
			return fmt.Errorf("store: local-only session missing: %w", err)
		}
	}
	return nil
}

// SessionLocalOnly reports a persisted restriction, including after leaving a ward.
func (s *Store) SessionLocalOnly(sessionID string) (bool, error) {
	var value int
	err := s.db.QueryRow(`SELECT 1 FROM session_local_policy WHERE session_id = ?`, sessionID).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: read local-only session: %w", err)
	}
	return true, nil
}

// ClearSession removes transcript and policy in one transaction.
func (s *Store) ClearSession(sessionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin clear: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	if err := clearChatUsage(tx, sessionID); err != nil {
		return err
	}
	for _, query := range []string{
		`INSERT INTO attachment_epochs(session_id,epoch) VALUES(?,1) ON CONFLICT(session_id) DO UPDATE SET epoch=epoch+1`,
		`DELETE FROM chat_attachments WHERE session_id = ?`,
		`DELETE FROM chat_attachment_submissions WHERE session_id = ?`,
		`INSERT OR IGNORE INTO retired_session_children_v1(session_id,execution_id) SELECT session_id,id FROM executions WHERE session_id=? AND parent_id IS NOT NULL`,
		`DELETE FROM compactions WHERE session_id = ?`,
		`DELETE FROM child_feed_occurrences WHERE session_id = ?`,
		`DELETE FROM guarded_child_feed_occurrences WHERE session_id = ?`,
		`DELETE FROM mcp_root_history_v2 WHERE session_id = ?`,
		`DELETE FROM mcp_root_history_v3 WHERE session_id = ?`,
		`DELETE FROM guarded_child_mcp_history_v1 WHERE session_id = ?`,
		`DELETE FROM native_fetch_history_v1 WHERE session_id = ?`,
		`DELETE FROM ward_read_history_v1 WHERE session_id = ?`,
		`DELETE FROM control_root_history_v1 WHERE session_id = ?`,
		`DELETE FROM control_root_refusals_v1 WHERE session_id = ?`,
		`DELETE FROM guarded_child_control_history_v1 WHERE session_id = ?`,
		`DELETE FROM guarded_child_native_fetch_v1 WHERE session_id = ?`,
		`DELETE FROM native_fetch_refusals_v1 WHERE session_id = ?`,
		`DELETE FROM mcp_refusals_v1 WHERE session_id = ?`,
		`DELETE FROM native_fetch_ward_v1 WHERE session_id = ?`,
		`DELETE FROM steering_receipts_v1 WHERE session_id = ?`,
		`DELETE FROM steering_receipt_counters_v1 WHERE session_id = ?`,
		`DELETE FROM delegation_full_selections_v1 WHERE session_id = ?`,
		`DELETE FROM delegation_full_selection_markers_v1 WHERE session_id = ?`,
		`DELETE FROM delegation_full_selection_counts_v1 WHERE session_id = ?`,
		`DELETE FROM delegation_round_selection_v1 WHERE session_id = ?`,
		`DELETE FROM posts WHERE session_id = ?`,
		`DELETE FROM follows WHERE session_id = ?`,
		`DELETE FROM messages WHERE session_id = ?`,
		`DELETE FROM managed_jobs_v1 WHERE session_id = ?`,
		`DELETE FROM timeline_events WHERE session_id = ?`,
		`DELETE FROM session_local_policy WHERE session_id = ?`,
		`DELETE FROM session_distillation_exclusions WHERE session_id = ?`,
		`DELETE FROM research_intents WHERE session_id = ?`,
	} {
		if _, err := tx.Exec(query, sessionID); err != nil {
			return fmt.Errorf("store: clear session: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit clear: %w", err)
	}
	return nil
}
