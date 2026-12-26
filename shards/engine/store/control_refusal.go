package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
)

// ControlRefusal is the only model-visible content of a recorded denial.
const ControlRefusal = "error: builtin call not approved"

// ControlRefusalReference identifies one host-recorded fixed refusal.
type ControlRefusalReference struct {
	MessageID, SessionID, ExecutionID, Agent, AttemptID, Tool, ArgsDigest string
	Seq, RowID                                                            int64
}

const controlRefusalSQL = `
CREATE TABLE IF NOT EXISTS control_root_refusals_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 tool TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_control_root_refusals_v1_session ON control_root_refusals_v1(session_id,execution_id);
`

// SaveRootControlRefusal atomically records only the fixed denial, bound to
// the persisted root call and active attempt. A missing receipt is unknown.
func (s *Store) SaveRootControlRefusal(ctx context.Context, ref ControlRefusalReference, args string) error {
	_, err := s.SaveRootControlRefusalReference(ctx, ref, args)
	return err
}

// SaveRootControlRefusalReference returns the occurrence identity only after
// the fixed refusal and receipt have committed together.
func (s *Store) SaveRootControlRefusalReference(ctx context.Context, ref ControlRefusalReference, args string) (ControlRefusalReference, error) {
	if ref.MessageID == "" || ref.SessionID == "" || ref.ExecutionID == "" || ref.Agent == "" || ref.AttemptID == "" || (ref.Tool != "echo" && ref.Tool != "clock.now") || len(args) == 0 || len(args) > 65536 {
		return ControlRefusalReference{}, fmt.Errorf("store: invalid control refusal")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ControlRefusalReference{}, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve original error
	var callID string
	var start int64
	err = tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=? AND a.session_id=m.session_id AND a.execution_id=m.execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name=? AND m.agent=? AND e.parent_id IS NULL AND e.delegation='root' AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id)))`, ref.AttemptID, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.Tool, ref.Agent).Scan(&ref.Seq, &callID, &start)
	if err != nil || ref.Seq <= 0 || callID == "" {
		return ControlRefusalReference{}, fmt.Errorf("store: control refusal occurrence unavailable")
	}
	actual, err := persistedToolCallArgs(ctx, tx, ref.SessionID, ref.ExecutionID, start, ref.Seq, callID, ref.Tool)
	if err != nil || actual != args {
		return ControlRefusalReference{}, fmt.Errorf("store: control refusal call does not match")
	}
	if err = saveDelegationView(tx, ref.MessageID, ControlRefusal, false); err != nil {
		return ControlRefusalReference{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&ref.RowID); err != nil {
		return ControlRefusalReference{}, err
	}
	hash := sha256.Sum256([]byte(args))
	ref.ArgsDigest = hex.EncodeToString(hash[:])
	_, err = tx.ExecContext(ctx, `INSERT INTO control_root_refusals_v1(message_id,session_id,execution_id,agent,attempt_id,tool,args_digest,view_rowid) VALUES(?,?,?,?,?,?,?,?)`, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.Agent, ref.AttemptID, ref.Tool, ref.ArgsDigest, ref.RowID)
	if err != nil {
		return ControlRefusalReference{}, fmt.Errorf("store: save control refusal: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ControlRefusalReference{}, err
	}
	return ref, nil
}

func validateControlRefusal(ctx context.Context, db queryer, ref ControlRefusalReference) error {
	if ref.MessageID == "" || ref.Agent == "" || ref.AttemptID == "" || ref.Seq <= 0 || ref.RowID <= 0 || len(ref.ArgsDigest) != 64 || (ref.Tool != "echo" && ref.Tool != "clock.now") {
		return fmt.Errorf("store: invalid control refusal")
	}
	var callID string
	var start int64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(m.tool_call_id,''),a.start_seq FROM control_root_refusals_v1 r JOIN messages m ON m.id=r.message_id AND m.session_id=r.session_id AND m.execution_id=r.execution_id AND m.agent=r.agent AND m.seq=? AND m.role='tool' AND m.tool_name=r.tool JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id AND e.parent_id IS NULL AND e.delegation='root' JOIN goal_attempts a ON a.id=r.attempt_id AND a.session_id=r.session_id AND a.execution_id=r.execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) JOIN delegation_result_views v ON v.message_id=m.id AND v.rowid=r.view_rowid AND v.readable=0 AND v.view=? WHERE r.message_id=? AND r.session_id=? AND r.execution_id=? AND r.agent=? AND r.attempt_id=? AND r.tool=? AND r.args_digest=? AND r.view_rowid=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, ref.Seq, ControlRefusal, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.Agent, ref.AttemptID, ref.Tool, ref.ArgsDigest, ref.RowID).Scan(&callID, &start)
	if err != nil || callID == "" {
		return fmt.Errorf("store: control refusal changed or is unavailable")
	}
	args, err := persistedToolCallArgs(ctx, db, ref.SessionID, ref.ExecutionID, start, ref.Seq, callID, ref.Tool)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(args))
	if hex.EncodeToString(hash[:]) != ref.ArgsDigest {
		return fmt.Errorf("store: control refusal call changed")
	}
	return nil
}

func controlRefusalSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string) ([]ControlRefusalReference, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(r.message_id AS BLOB))<=512 THEN r.message_id ELSE '' END,CASE WHEN length(CAST(r.agent AS BLOB))<=256 THEN r.agent ELSE '' END,CASE WHEN length(CAST(r.attempt_id AS BLOB))<=512 THEN r.attempt_id ELSE '' END,CASE WHEN length(CAST(r.tool AS BLOB))<=64 THEN r.tool ELSE '' END,CASE WHEN length(CAST(r.args_digest AS BLOB))=64 THEN r.args_digest ELSE '' END,r.view_rowid,COALESCE(m.seq,0) FROM control_root_refusals_v1 r LEFT JOIN messages m ON m.id=r.message_id WHERE r.session_id=? AND r.execution_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, err
	}
	var refs []ControlRefusalReference
	for rows.Next() {
		var ref ControlRefusalReference
		ref.SessionID, ref.ExecutionID = sessionID, rootID
		if err = rows.Scan(&ref.MessageID, &ref.Agent, &ref.AttemptID, &ref.Tool, &ref.ArgsDigest, &ref.RowID, &ref.Seq); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if len(refs) >= 128 {
			_ = rows.Close()
			return nil, fmt.Errorf("store: control refusal history exceeds safety limits")
		}
		refs = append(refs, ref)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if err = validateControlRefusal(ctx, tx, ref); err != nil {
			return nil, err
		}
	}
	return refs, nil
}
