package store

import (
	"context"
	"fmt"
	"strings"
)

// NativeFetchRefusal is the fixed model-facing result for a denied fetch.
const NativeFetchRefusal = "error: fetch not approved"

// nonSourceNativeFetch reports a karta_fetch_url row that carries no server
// content. An approved projection always begins with "Source: <url>"
// (tools/retrieval.go); a failure or refusal is recorded as "error: …". Such
// a row is never a source, so it cannot be a provenance gap on continuation.
func nonSourceNativeFetch(content string) bool { return strings.HasPrefix(content, "error: ") }

const nativeFetchRefusalSQL = `
CREATE TABLE IF NOT EXISTS native_fetch_refusals_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_native_fetch_refusals_v1_session ON native_fetch_refusals_v1(session_id);
`

// SaveNativeFetchRefusal proves a specific fetch result was replaced by a
// fixed non-source response. An absent receipt must never imply a refusal.
func (s *Store) SaveNativeFetchRefusal(ctx context.Context, messageID, sessionID, rootID, executionID, agent, attemptID string) error {
	if messageID == "" || sessionID == "" || rootID == "" || executionID == "" || agent == "" || attemptID == "" {
		return fmt.Errorf("store: native fetch refusal identity unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup
	result, err := tx.ExecContext(ctx, `INSERT INTO native_fetch_refusals_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id)
 SELECT m.id,m.session_id,a.execution_id,m.execution_id,m.agent,a.id FROM messages m JOIN goal_attempts a ON a.id=? AND a.session_id=m.session_id AND a.execution_id=? AND a.status='running' AND a.start_seq<m.seq
 JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id
 WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.agent=? AND m.role='tool' AND m.tool_name='karta_fetch_url'
 AND ((m.execution_id=a.execution_id AND e.parent_id IS NULL AND e.delegation='root') OR EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 c WHERE c.execution_id=e.id AND c.session_id=e.session_id AND c.parent_id=e.parent_id AND c.agent=e.agent AND e.delegation=e.agent AND c.root_execution_id=a.execution_id AND c.attempt_id=a.id))
 AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id)))
 AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id)`, attemptID, rootID, messageID, sessionID, executionID, agent)
	if err != nil {
		return fmt.Errorf("store: save native fetch refusal: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("store: native fetch refusal occurrence unavailable")
	}
	if err = saveDelegationView(tx, messageID, NativeFetchRefusal, false); err != nil {
		return err
	}
	return tx.Commit()
}

// validNativeFetchRefusal checks the receipt and fixed projection in the
// caller's snapshot or source lease, including the original attempt boundary.
func validNativeFetchRefusal(ctx context.Context, db queryer, sessionID, rootID, messageID string, seq int64) (bool, error) {
	var valid bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_fetch_refusals_v1 r JOIN messages m ON m.id=r.message_id AND m.session_id=r.session_id AND m.execution_id=r.execution_id AND m.agent=r.agent AND m.seq=? AND m.role='tool' AND m.tool_name='karta_fetch_url' JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=r.attempt_id AND a.session_id=r.session_id AND a.execution_id=r.root_execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) JOIN delegation_result_views v ON v.message_id=m.id AND v.readable=0 AND v.view=? WHERE r.message_id=? AND r.session_id=? AND r.root_execution_id=? AND ((m.execution_id=r.root_execution_id AND e.parent_id IS NULL AND e.delegation='root') OR EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 c WHERE c.execution_id=e.id AND c.session_id=e.session_id AND c.parent_id=e.parent_id AND c.agent=e.agent AND e.delegation=e.agent AND c.root_execution_id=r.root_execution_id AND c.attempt_id=r.attempt_id)) AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq) AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 z WHERE z.session_id=m.session_id AND z.execution_id=m.execution_id))`, seq, NativeFetchRefusal, messageID, sessionID, rootID).Scan(&valid)
	return valid, err
}
