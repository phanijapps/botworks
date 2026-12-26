package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"zbot/zh/domain"
)

// ControlHistoryReference is an occurrence identity, not authorization to
// replay its result. Admission must recheck the receipt and current policy.
type ControlHistoryReference struct {
	MessageID, SessionID, ExecutionID, Agent, AttemptID string
	Class, ArgsDigest, ViewDigest                       string
	Seq, RowID, Bytes                                   int64
	SourceNamed                                         bool
}

const controlHistorySQL = `
CREATE TABLE IF NOT EXISTS control_root_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL CHECK(source_named IN (0,1)),
 attempt_id TEXT NOT NULL,
 class TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_control_root_history_v1_session ON control_root_history_v1(session_id,execution_id);
`

func controlClassTool(class string) string {
	switch class {
	case "builtin.echo.v1":
		return "echo"
	case "builtin.clock.v1":
		return "clock.now"
	default:
		return ""
	}
}

// SaveRootControlHistory atomically records a host-classified builtin's
// approved view and its exact persisted call. It does not authorize reuse.
func (s *Store) SaveRootControlHistory(ctx context.Context, ref ControlHistoryReference, args, view string) (ControlHistoryReference, error) {
	name := controlClassTool(ref.Class)
	if name == "" || ref.MessageID == "" || ref.SessionID == "" || ref.ExecutionID == "" || ref.Agent == "" || (!ref.SourceNamed && ref.Agent != "root") || ref.AttemptID == "" || len(args) == 0 || len(args) > 65536 || len(view) > 8192 {
		return ControlHistoryReference{}, fmt.Errorf("store: invalid control occurrence")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ControlHistoryReference{}, fmt.Errorf("store: begin control occurrence: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve original failure
	var callID string
	var start int64
	err = tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=? AND a.session_id=m.session_id AND a.execution_id=m.execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name=? AND m.agent=? AND e.parent_id IS NULL AND e.delegation='root' AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id)))`, ref.AttemptID, ref.MessageID, ref.SessionID, ref.ExecutionID, name, ref.Agent).Scan(&ref.Seq, &callID, &start)
	if err != nil || ref.Seq <= 0 || callID == "" {
		return ControlHistoryReference{}, fmt.Errorf("store: control occurrence unavailable")
	}
	actual, err := persistedToolCallArgs(ctx, tx, ref.SessionID, ref.ExecutionID, start, ref.Seq, callID, name)
	if err != nil || actual != args {
		return ControlHistoryReference{}, fmt.Errorf("store: control call arguments do not match")
	}
	if err = saveDelegationView(tx, ref.MessageID, view, true); err != nil {
		return ControlHistoryReference{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&ref.RowID); err != nil {
		return ControlHistoryReference{}, err
	}
	argsHash, viewHash := sha256.Sum256([]byte(args)), sha256.Sum256([]byte(view))
	ref.ArgsDigest, ref.ViewDigest, ref.Bytes = hex.EncodeToString(argsHash[:]), hex.EncodeToString(viewHash[:]), int64(len(view))
	_, err = tx.ExecContext(ctx, `INSERT INTO control_root_history_v1(message_id,session_id,execution_id,agent,source_named,attempt_id,class,args_digest,view_rowid,view_bytes,view_digest) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.Agent, ref.SourceNamed, ref.AttemptID, ref.Class, ref.ArgsDigest, ref.RowID, ref.Bytes, ref.ViewDigest)
	if err != nil {
		return ControlHistoryReference{}, fmt.Errorf("store: save control occurrence: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return ControlHistoryReference{}, fmt.Errorf("store: commit control occurrence: %w", err)
	}
	return ref, nil
}

// validateControlReference rechecks the exact receipt, projection and call
// under the caller's transaction; policy and recipient checks are separate.
func validateControlReference(ctx context.Context, tx queryer, r ControlHistoryReference) error {
	name := controlClassTool(r.Class)
	if name == "" || r.Seq <= 0 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 8192 || len(r.ArgsDigest) != 64 || len(r.ViewDigest) != 64 || (!r.SourceNamed && r.Agent != "root") {
		return fmt.Errorf("store: invalid control receipt")
	}
	var view sql.NullString
	var callID string
	var start int64
	err := tx.QueryRowContext(ctx, `SELECT CASE WHEN v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END,COALESCE(m.tool_call_id,''),a.start_seq FROM control_root_history_v1 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.agent=h.agent AND m.tool_name=? JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id AND e.parent_id IS NULL AND e.delegation='root' JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.execution_id=? AND h.agent=? AND h.source_named=? AND h.attempt_id=? AND h.class=? AND h.args_digest=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, r.Seq, name, r.MessageID, r.SessionID, r.ExecutionID, r.Agent, r.SourceNamed, r.AttemptID, r.Class, r.ArgsDigest, r.RowID, r.Bytes, r.ViewDigest).Scan(&view, &callID, &start)
	if err != nil || !view.Valid || callID == "" {
		return fmt.Errorf("store: control receipt changed or is unavailable")
	}
	viewHash := sha256.Sum256([]byte(view.String))
	if hex.EncodeToString(viewHash[:]) != r.ViewDigest {
		return fmt.Errorf("store: control approved view changed")
	}
	args, err := persistedToolCallArgs(ctx, tx, r.SessionID, r.ExecutionID, start, r.Seq, callID, name)
	if err != nil {
		return err
	}
	argsHash := sha256.Sum256([]byte(args))
	if hex.EncodeToString(argsHash[:]) != r.ArgsDigest {
		return fmt.Errorf("store: control call changed")
	}
	return nil
}

// controlRootSnapshot loads bounded occurrence identities in the same
// snapshot as root history. A later admission lease must revalidate them.
func controlRootSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string) ([]ControlHistoryReference, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,h.source_named,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,CASE WHEN length(CAST(h.class AS BLOB))<=64 THEN h.class ELSE '' END,CASE WHEN length(CAST(h.args_digest AS BLOB))=64 THEN h.args_digest ELSE '' END,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,h.view_rowid,h.view_bytes,COALESCE(m.seq,0) FROM control_root_history_v1 h LEFT JOIN messages m ON m.id=h.message_id WHERE h.session_id=? AND h.execution_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, err
	}
	var refs []ControlHistoryReference
	for rows.Next() {
		var r ControlHistoryReference
		var named int
		r.SessionID, r.ExecutionID = sessionID, rootID
		if err = rows.Scan(&r.MessageID, &r.Agent, &named, &r.AttemptID, &r.Class, &r.ArgsDigest, &r.ViewDigest, &r.RowID, &r.Bytes, &r.Seq); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if len(refs) >= 128 || r.MessageID == "" || r.Agent == "" || r.AttemptID == "" || (named != 0 && named != 1) || controlClassTool(r.Class) == "" {
			_ = rows.Close()
			return nil, fmt.Errorf("store: control history exceeds safety limits or is invalid")
		}
		r.SourceNamed = named == 1
		refs = append(refs, r)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if err = validateControlReference(ctx, tx, r); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// validateControlAdmission checks occurrence identities under the same short
// SQLite lease used for other sources. The caller must enforce current policy
// and every transitive dependency before binding a model request.
func validateControlAdmission(ctx context.Context, tx *sql.Conn, root domain.Actor, attemptID string, refs []ControlHistoryReference, refusals []ControlRefusalReference) error {
	if len(refs) == 0 && len(refusals) == 0 {
		return nil
	}
	if len(refs)+len(refusals) > 128 || attemptID == "" {
		return fmt.Errorf("store: control history exceeds admission limits")
	}
	var start int64
	if err := tx.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("store: control history has no current attempt")
	}
	var overlaps int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlaps); err != nil || overlaps != 0 {
		return fmt.Errorf("store: control history has overlapping or newer attempts")
	}
	for _, ref := range refs {
		if ref.SessionID != root.SessionID || ref.ExecutionID != root.ExecutionID || (ref.AttemptID != attemptID && ref.Seq >= start) || (ref.AttemptID == attemptID && ref.Seq <= start) {
			return fmt.Errorf("store: control history has an invalid boundary")
		}
		if err := validateControlReference(ctx, tx, ref); err != nil {
			return err
		}
	}
	known := make(map[string]int64, len(refs)+len(refusals))
	for _, ref := range refs {
		known[ref.MessageID] = ref.Seq
	}
	for _, ref := range refusals {
		if ref.SessionID != root.SessionID || ref.ExecutionID != root.ExecutionID || (ref.AttemptID != attemptID && ref.Seq >= start) || (ref.AttemptID == attemptID && ref.Seq <= start) {
			return fmt.Errorf("store: control refusal has an invalid boundary")
		}
		if err := validateControlRefusal(ctx, tx, ref); err != nil {
			return err
		}
		if _, exists := known[ref.MessageID]; exists {
			return fmt.Errorf("store: conflicting control receipts")
		}
		known[ref.MessageID] = ref.Seq
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,seq FROM messages WHERE session_id=? AND execution_id=? AND role='tool' AND tool_name IN ('echo','clock.now') AND seq<? LIMIT 129`, root.SessionID, root.ExecutionID, start)
	if err != nil {
		return fmt.Errorf("store: control coverage unavailable")
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		var id string
		var seq int64
		if err = rows.Scan(&id, &seq); err != nil {
			return err
		}
		count++
		if count > 128 || seq <= 0 || known[id] != seq {
			return fmt.Errorf("store: control result lacks authorization provenance")
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return ctx.Err()
}
