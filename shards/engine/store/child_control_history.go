package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
)

// A separate versioned audit distinguishes children whose builtin calls were
// recorded from older children whose native/MCP audits did not cover them.
const childControlHistorySQL = `
CREATE TABLE IF NOT EXISTS guarded_child_control_audits_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_control_audits_v1_session ON guarded_child_control_audits_v1(session_id);
CREATE TABLE IF NOT EXISTS guarded_child_control_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 class TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_control_history_v1_session ON guarded_child_control_history_v1(session_id);
`

func recordChildControlAudit(tx *sql.Tx, id, sessionID, parentID, agent, rootID, attemptID string) error {
	result, err := tx.Exec(`INSERT INTO guarded_child_control_audits_v1(execution_id,session_id,root_execution_id,parent_id,agent,attempt_id)
 SELECT execution_id,session_id,root_execution_id,parent_id,agent,attempt_id FROM guarded_child_native_audits_v1 c
 WHERE c.execution_id=? AND c.session_id=? AND c.parent_id=? AND c.agent=? AND c.root_execution_id=? AND c.attempt_id=?
 AND (c.parent_id=c.root_execution_id OR EXISTS(SELECT 1 FROM guarded_child_control_audits_v1 p WHERE p.execution_id=c.parent_id AND p.session_id=c.session_id AND p.root_execution_id=c.root_execution_id AND p.attempt_id=c.attempt_id))`, id, sessionID, parentID, agent, rootID, attemptID)
	if err != nil {
		return fmt.Errorf("store: child control audit: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("store: child control audit ancestry unavailable")
	}
	return nil
}

// SaveChildControlHistory commits a child builtin's approved view and call
// identity together. Admission must separately check ancestry and policy.
func (s *Store) SaveChildControlHistory(ctx context.Context, rootID string, ref ControlHistoryReference, args, view string) (ControlHistoryReference, error) {
	return s.saveChildControlOccurrence(ctx, rootID, ref, args, view, false)
}

// SaveChildControlRefusal records a fixed denial without retaining rejected output.
func (s *Store) SaveChildControlRefusal(ctx context.Context, rootID string, ref ControlHistoryReference, args string) error {
	_, err := s.SaveChildControlRefusalReference(ctx, rootID, ref, args)
	return err
}

// SaveChildControlRefusalReference returns the fixed refusal identity only
// after its view and guarded receipt commit together.
func (s *Store) SaveChildControlRefusalReference(ctx context.Context, rootID string, ref ControlHistoryReference, args string) (ControlHistoryReference, error) {
	switch ref.Class {
	case "echo":
		ref.Class = "refusal.echo.v1"
	case "clock.now":
		ref.Class = "refusal.clock.v1"
	default:
		return ControlHistoryReference{}, fmt.Errorf("store: invalid child control refusal")
	}
	return s.saveChildControlOccurrence(ctx, rootID, ref, args, ControlRefusal, true)
}

func childControlClassTool(class string) (string, bool) {
	switch class {
	case "refusal.echo.v1":
		return "echo", true
	case "refusal.clock.v1":
		return "clock.now", true
	default:
		return controlClassTool(class), false
	}
}

func (s *Store) saveChildControlOccurrence(ctx context.Context, rootID string, ref ControlHistoryReference, args, view string, refusal bool) (ControlHistoryReference, error) {
	name, isRefusal := childControlClassTool(ref.Class)
	if isRefusal != refusal || (refusal && view != ControlRefusal) {
		return ControlHistoryReference{}, fmt.Errorf("store: invalid child control occurrence class")
	}
	if rootID == "" || name == "" || ref.MessageID == "" || ref.SessionID == "" || ref.ExecutionID == "" || ref.Agent == "" || !ref.SourceNamed || ref.AttemptID == "" || len(args) == 0 || len(args) > 65536 || len(view) > 8192 {
		return ControlHistoryReference{}, fmt.Errorf("store: invalid child control occurrence")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ControlHistoryReference{}, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve original failure
	var callID string
	var start int64
	err = tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN guarded_child_control_audits_v1 c ON c.execution_id=m.execution_id AND c.session_id=m.session_id AND c.agent=m.agent JOIN guarded_child_native_audits_v1 n ON n.execution_id=c.execution_id AND n.session_id=c.session_id AND n.root_execution_id=c.root_execution_id AND n.parent_id=c.parent_id AND n.agent=c.agent AND n.attempt_id=c.attempt_id JOIN guarded_child_mcp_audits_v1 z ON z.execution_id=c.execution_id AND z.session_id=c.session_id AND z.root_execution_id=c.root_execution_id AND z.parent_id=c.parent_id AND z.agent=c.agent AND z.attempt_id=c.attempt_id JOIN executions e ON e.id=c.execution_id AND e.session_id=c.session_id AND e.parent_id=c.parent_id AND e.agent=c.agent AND e.delegation=c.agent JOIN goal_attempts a ON a.id=c.attempt_id AND a.session_id=c.session_id AND a.execution_id=c.root_execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name=? AND m.agent=? AND c.root_execution_id=? AND c.attempt_id=? AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts x WHERE x.session_id=a.session_id AND (x.start_seq>a.start_seq OR (x.status='running' AND x.id!=a.id))) AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id)`, ref.MessageID, ref.SessionID, ref.ExecutionID, name, ref.Agent, rootID, ref.AttemptID).Scan(&ref.Seq, &callID, &start)
	if err != nil || ref.Seq <= 0 || callID == "" {
		return ControlHistoryReference{}, fmt.Errorf("store: child control occurrence unavailable")
	}
	actual, err := persistedToolCallArgs(ctx, tx, ref.SessionID, ref.ExecutionID, start, ref.Seq, callID, name)
	if err != nil || actual != args {
		return ControlHistoryReference{}, fmt.Errorf("store: child control call does not match")
	}
	if err = saveDelegationView(tx, ref.MessageID, view, !refusal); err != nil {
		return ControlHistoryReference{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&ref.RowID); err != nil {
		return ControlHistoryReference{}, err
	}
	argsHash, viewHash := sha256.Sum256([]byte(args)), sha256.Sum256([]byte(view))
	ref.ArgsDigest, ref.ViewDigest, ref.Bytes = hex.EncodeToString(argsHash[:]), hex.EncodeToString(viewHash[:]), int64(len(view))
	_, err = tx.ExecContext(ctx, `INSERT INTO guarded_child_control_history_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id,class,args_digest,view_rowid,view_bytes,view_digest) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, ref.MessageID, ref.SessionID, rootID, ref.ExecutionID, ref.Agent, ref.AttemptID, ref.Class, ref.ArgsDigest, ref.RowID, ref.Bytes, ref.ViewDigest)
	if err != nil {
		return ControlHistoryReference{}, fmt.Errorf("store: save child control occurrence: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return ControlHistoryReference{}, fmt.Errorf("store: commit child control occurrence: %w", err)
	}
	return ref, nil
}
