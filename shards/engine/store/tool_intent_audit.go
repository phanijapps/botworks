package store

import (
	"context"
	"database/sql"
	"fmt"
)

// The attempt marker starts coverage before any model call. The trigger writes
// the intent tombstone in the same SQLite statement as the assistant message.
// The tombstone intentionally does not reference that message: deleting a
// message must not erase evidence that an intent was once recorded.
const toolIntentAuditSQL = `
CREATE TABLE IF NOT EXISTS tool_intent_attempts_v1 (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 session_id TEXT NOT NULL,
 root_id TEXT NOT NULL,
 start_seq INTEGER NOT NULL,
 intent_count INTEGER NOT NULL DEFAULT 0,
 count_valid INTEGER NOT NULL DEFAULT 0 CHECK(count_valid IN (0,1))
);
CREATE TABLE IF NOT EXISTS tool_intent_receipts_v1 (
 message_id TEXT PRIMARY KEY,
 attempt_id TEXT NOT NULL REFERENCES tool_intent_attempts_v1(attempt_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 seq INTEGER NOT NULL,
 agent TEXT NOT NULL,
 calls TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tool_intent_receipts_attempt_v1 ON tool_intent_receipts_v1(attempt_id,seq);
CREATE TABLE IF NOT EXISTS tool_intent_bindings_v1 (
 message_id TEXT PRIMARY KEY,
 attempt_id TEXT NOT NULL REFERENCES tool_intent_attempts_v1(attempt_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 seq INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tool_intent_children_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL REFERENCES tool_intent_attempts_v1(attempt_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_tool_intent_children_attempt_v1 ON tool_intent_children_v1(attempt_id,execution_id);
`

// Installed only after the legacy messages.agent migration has completed.
const toolIntentTriggerSQL = `
CREATE TRIGGER IF NOT EXISTS record_tool_intent_v2 AFTER INSERT ON messages
WHEN NEW.role='assistant' AND NEW.tool_calls IS NOT NULL AND NEW.tool_calls!='' AND NEW.tool_calls!='[]'
BEGIN
 INSERT INTO tool_intent_receipts_v1(message_id,attempt_id,session_id,execution_id,seq,agent,calls)
 SELECT NEW.id,a.attempt_id,NEW.session_id,NEW.execution_id,NEW.seq,COALESCE(NEW.agent,''),NEW.tool_calls
 FROM tool_intent_attempts_v1 a JOIN goal_attempts g ON g.id=a.attempt_id
 WHERE a.session_id=NEW.session_id AND g.status='running' AND NEW.seq>a.start_seq
 ORDER BY a.start_seq DESC LIMIT 1;
 UPDATE tool_intent_attempts_v1 SET intent_count=intent_count+1
 WHERE attempt_id=(SELECT attempt_id FROM tool_intent_receipts_v1 WHERE message_id=NEW.id);
END;
`

// migrateIntentTrigger holds SQLite's writer lock across the legacy schema
// checks and trigger installation. Concurrent opens cannot drop a trigger
// after another opener has returned a usable store.
func migrateIntentTrigger(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin intent audit migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit or failure
	if _, err = tx.Exec(`UPDATE app_settings SET value=value WHERE 0`); err != nil {
		return fmt.Errorf("store: lock intent audit migration: %w", err)
	}
	cols, err := tableColumns(tx, "messages")
	if err != nil {
		return err
	}
	if !cols["agent"] {
		if _, err = tx.Exec(`DROP TRIGGER IF EXISTS record_tool_intent_v1`); err != nil {
			return fmt.Errorf("store: remove premature intent trigger: %w", err)
		}
		if _, err = tx.Exec(`DROP TRIGGER IF EXISTS record_tool_intent_v2`); err != nil {
			return fmt.Errorf("store: remove premature intent trigger: %w", err)
		}
	}
	if err = migrateSessionType(tx); err != nil {
		return err
	}
	if err = migrateMessagesAgent(tx); err != nil {
		return err
	}
	cols, err = tableColumns(tx, "tool_intent_attempts_v1")
	if err != nil {
		return err
	}
	if !cols["intent_count"] {
		if _, err = tx.Exec(`ALTER TABLE tool_intent_attempts_v1 ADD COLUMN intent_count INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("store: add intent count: %w", err)
		}
	}
	if !cols["count_valid"] {
		if _, err = tx.Exec(`ALTER TABLE tool_intent_attempts_v1 ADD COLUMN count_valid INTEGER NOT NULL DEFAULT 0 CHECK(count_valid IN (0,1))`); err != nil {
			return fmt.Errorf("store: add intent count coverage: %w", err)
		}
	}
	if _, err = tx.Exec(`DROP TRIGGER IF EXISTS record_tool_intent_v1`); err != nil {
		return fmt.Errorf("store: replace old intent trigger: %w", err)
	}
	if _, err = tx.Exec(toolIntentTriggerSQL); err != nil {
		return fmt.Errorf("store: install tool intent audit: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("store: commit intent audit migration: %w", err)
	}
	return nil
}

// recordChildIntentAudit binds child ownership without asserting anything
// about which source types the child dispatcher can audit.
func recordChildIntentAudit(tx *sql.Tx, id, sessionID, parentID, agent, rootID, attemptID string) error {
	result, err := tx.Exec(`INSERT INTO tool_intent_children_v1(execution_id,session_id,root_execution_id,parent_id,agent,attempt_id) SELECT ?,a.session_id,a.root_id,?,?,a.attempt_id FROM tool_intent_attempts_v1 a JOIN goal_attempts g ON g.id=a.attempt_id AND g.session_id=a.session_id AND g.execution_id=a.root_id JOIN executions root ON root.id=a.root_id AND root.session_id=a.session_id WHERE a.attempt_id=? AND a.session_id=? AND a.root_id=? AND g.status='running' AND root.parent_id IS NULL AND root.delegation='root' AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.attempt_id))) AND (?=a.root_id OR EXISTS(SELECT 1 FROM tool_intent_children_v1 p WHERE p.execution_id=? AND p.session_id=a.session_id AND p.root_execution_id=a.root_id AND p.attempt_id=a.attempt_id))`, id, parentID, agent, attemptID, sessionID, rootID, parentID, parentID)
	if err != nil {
		return fmt.Errorf("store: child intent audit: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("store: child intent ancestry or attempt is unavailable")
	}
	return nil
}

// ToolIntentReceipt pins a persisted assistant tool-call batch. It does not
// identify the outputs, prove a tool's identity or authorize any result.
type ToolIntentReceipt struct {
	MessageID, ExecutionID, Agent, Calls string
	Seq                                  int64
}

// SnapshotToolIntents checks both directions: every receipt still has the
// original message and every retained tool-call batch has a bound receipt. A
// legacy or unbound batch is never promoted into proof. Unbound late writes on
// a reused root and coordinated tampering with every audit copy remain ambiguous.
func (s *Store) SnapshotToolIntents(ctx context.Context, sessionID, attemptID string) ([]ToolIntentReceipt, error) {
	result, _, err := s.SnapshotToolIntentCheckpoint(ctx, sessionID, attemptID)
	return result, err
}

// SnapshotToolIntentCheckpoint captures the audit and its session sequence in
// one read transaction. It does not prove tool-output provenance.
func (s *Store) SnapshotToolIntentCheckpoint(ctx context.Context, sessionID, attemptID string) ([]ToolIntentReceipt, int64, error) {
	if sessionID == "" || attemptID == "" {
		return nil, 0, fmt.Errorf("tool intent audit boundary is invalid")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	result, end, err := readToolIntents(ctx, tx, sessionID, attemptID, 32*1024*1024)
	if err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(); err != nil {
		return nil, 0, err
	}
	return result, end, nil
}

type intentQueryer interface {
	queryer
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readToolIntents(ctx context.Context, db intentQueryer, sessionID, attemptID string, maxBytes int64) ([]ToolIntentReceipt, int64, error) {
	var err error
	var root string
	var start, end, expectedCount int64
	var countValid bool
	err = db.QueryRowContext(ctx, `SELECT a.root_id,a.start_seq,COALESCE(g.end_seq,(SELECT COALESCE(MAX(seq),0) FROM messages WHERE session_id=a.session_id)),a.intent_count,a.count_valid FROM tool_intent_attempts_v1 a JOIN goal_attempts g ON g.id=a.attempt_id AND g.session_id=a.session_id AND g.execution_id=a.root_id AND g.start_seq=a.start_seq JOIN executions e ON e.id=a.root_id AND e.session_id=a.session_id AND e.parent_id IS NULL AND e.delegation='root' WHERE a.attempt_id=? AND a.session_id=?`, attemptID, sessionID).Scan(&root, &start, &end, &expectedCount, &countValid)
	if err != nil || root == "" || start <= 0 || end < start || !countValid || expectedCount < 0 || expectedCount > 1024 {
		return nil, 0, fmt.Errorf("tool intent audit marker is unavailable or changed")
	}
	var encodedBytes int64
	if maxBytes < 0 {
		return nil, 0, fmt.Errorf("tool intent audit limit is invalid")
	}
	if err = db.QueryRowContext(ctx, `SELECT COALESCE(SUM(length(CAST(calls AS BLOB))),0) FROM tool_intent_receipts_v1 WHERE attempt_id=? AND session_id=?`, attemptID, sessionID).Scan(&encodedBytes); err != nil || encodedBytes < 0 || encodedBytes > maxBytes {
		return nil, 0, fmt.Errorf("tool intent audit exceeds safety limits")
	}
	var overlap bool
	if err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goal_attempts g WHERE g.session_id=? AND g.id!=? AND g.start_seq<=? AND (g.end_seq IS NULL OR g.end_seq>=?))`, sessionID, attemptID, end, start).Scan(&overlap); err != nil || overlap {
		return nil, 0, fmt.Errorf("tool intent audit has overlapping attempts")
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(r.message_id AS BLOB))<=512 THEN r.message_id ELSE '' END,CASE WHEN length(CAST(r.execution_id AS BLOB))<=512 THEN r.execution_id ELSE '' END,CASE WHEN length(CAST(r.agent AS BLOB))<=256 THEN r.agent ELSE '' END,r.seq,CASE WHEN length(CAST(r.calls AS BLOB))<=1048576 THEN r.calls ELSE '' END,CASE WHEN m.id IS NOT NULL AND m.session_id=r.session_id AND m.execution_id=r.execution_id AND m.seq=r.seq AND m.role='assistant' AND COALESCE(m.agent,'')=r.agent AND m.tool_calls=r.calls AND EXISTS(SELECT 1 FROM tool_intent_bindings_v1 b WHERE b.message_id=r.message_id AND b.attempt_id=r.attempt_id AND b.session_id=r.session_id AND b.execution_id=r.execution_id AND b.seq=r.seq) AND (r.execution_id=? OR EXISTS(SELECT 1 FROM tool_intent_children_v1 a JOIN executions e ON e.id=a.execution_id AND e.session_id=a.session_id AND e.parent_id=a.parent_id AND e.agent=a.agent AND e.delegation=a.agent WHERE a.execution_id=r.execution_id AND a.session_id=r.session_id AND a.root_execution_id=? AND a.attempt_id=r.attempt_id AND a.agent=r.agent)) THEN 1 ELSE 0 END FROM tool_intent_receipts_v1 r LEFT JOIN messages m ON m.id=r.message_id WHERE r.attempt_id=? AND r.session_id=? ORDER BY r.seq LIMIT 1025`, root, root, attemptID, sessionID)
	if err != nil {
		return nil, 0, err
	}
	var result []ToolIntentReceipt
	var total int64
	for rows.Next() {
		var item ToolIntentReceipt
		var valid bool
		if err = rows.Scan(&item.MessageID, &item.ExecutionID, &item.Agent, &item.Seq, &item.Calls, &valid); err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		total += int64(len(item.Calls))
		if len(result) >= 1024 || total > maxBytes || !valid || item.MessageID == "" || item.ExecutionID == "" || item.Calls == "" || item.Seq <= start || item.Seq > end {
			_ = rows.Close()
			return nil, 0, fmt.Errorf("tool intent receipt changed or exceeds safety limits")
		}
		result = append(result, item)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, 0, err
	}
	if int64(len(result)) != expectedCount {
		return nil, 0, fmt.Errorf("tool intent audit count changed or is incomplete")
	}
	var missing bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=? AND m.seq>? AND m.seq<=? AND m.role='assistant' AND m.tool_calls IS NOT NULL AND m.tool_calls!='' AND m.tool_calls!='[]' AND NOT EXISTS(SELECT 1 FROM tool_intent_receipts_v1 r WHERE r.message_id=m.id AND r.attempt_id=? AND r.session_id=m.session_id AND r.execution_id=m.execution_id AND r.seq=m.seq))`, sessionID, start, end, attemptID).Scan(&missing)
	if err != nil || missing {
		return nil, 0, fmt.Errorf("tool intent audit is incomplete")
	}
	var orphan bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tool_intent_bindings_v1 b WHERE b.attempt_id=? AND b.session_id=? AND NOT EXISTS(SELECT 1 FROM tool_intent_receipts_v1 r WHERE r.message_id=b.message_id AND r.attempt_id=b.attempt_id AND r.session_id=b.session_id AND r.execution_id=b.execution_id AND r.seq=b.seq))`, attemptID, sessionID).Scan(&orphan)
	if err != nil || orphan {
		return nil, 0, fmt.Errorf("tool intent binding has no receipt")
	}
	var late bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages m JOIN tool_intent_children_v1 a ON a.execution_id=m.execution_id AND a.session_id=m.session_id WHERE a.attempt_id=? AND a.root_execution_id=? AND m.session_id=? AND m.seq>? AND m.role='assistant' AND m.tool_calls IS NOT NULL AND m.tool_calls!='' AND m.tool_calls!='[]' UNION ALL SELECT 1 FROM tool_intent_receipts_v1 r JOIN tool_intent_children_v1 a ON a.execution_id=r.execution_id AND a.session_id=r.session_id WHERE a.attempt_id=? AND a.root_execution_id=? AND r.session_id=? AND r.seq>?)`, attemptID, root, sessionID, end, attemptID, root, sessionID, end).Scan(&late)
	if err != nil || late {
		return nil, 0, fmt.Errorf("tool intent audit has late child activity")
	}
	return result, end, nil
}
