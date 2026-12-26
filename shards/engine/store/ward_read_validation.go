package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"unicode/utf8"
)

// ValidateWardReadHistory rechecks an occurrence, not its current permissions
// or transitive dependencies. Model admission must perform those checks under
// the source lease immediately before binding a request.
func (s *Store) ValidateWardReadHistory(ctx context.Context, ref WardReadHistoryReference) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	if err = validateWardReadHistory(ctx, tx, ref); err != nil {
		return err
	}
	return tx.Commit()
}

func validateWardReadHistory(ctx context.Context, db queryer, r WardReadHistoryReference) error {
	if r.MessageID == "" || r.SessionID == "" || r.RootID == "" || r.ExecutionID == "" || r.Agent == "" || r.AttemptID == "" || (!r.SourceNamed && (r.ExecutionID != r.RootID || r.Agent != "root")) || r.Seq <= 0 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 32*1024*1024 || len(r.ArgsDigest) != 64 || len(r.ViewDigest) != 64 || (!r.Failed && r.Ward.Ward == "") || !validNativeWardIdentity(r.Ward) {
		return fmt.Errorf("store: invalid ward read receipt")
	}
	var view sql.NullString
	var callID string
	var start int64
	outcome := "success"
	if r.Failed {
		outcome = "failed"
	}
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN h.view_bytes BETWEEN 0 AND 33554432 AND v.rowid=h.view_rowid AND v.readable=CASE WHEN h.outcome='failed' THEN 0 ELSE 1 END AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END,COALESCE(m.tool_call_id,''),a.start_seq FROM ward_read_history_v1 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.tool_name='read' AND m.agent=h.agent JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.root_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) JOIN sessions s ON s.id=h.session_id AND (h.outcome='failed' OR COALESCE(s.ward,'')=h.ward) LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.root_id=? AND h.execution_id=? AND h.agent=? AND h.source_named=? AND h.attempt_id=? AND h.args_digest=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND h.ward=? AND h.ward_token=? AND h.ward_policy=? AND h.outcome=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq) AND ((h.execution_id=h.root_id AND e.parent_id IS NULL AND e.delegation='root') OR (h.execution_id!=h.root_id AND EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 n JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=n.execution_id AND c.session_id=n.session_id AND c.root_execution_id=n.root_execution_id AND c.parent_id=n.parent_id AND c.agent=n.agent AND c.attempt_id=n.attempt_id WHERE n.execution_id=e.id AND n.session_id=e.session_id AND n.root_execution_id=h.root_id AND n.attempt_id=a.id AND n.parent_id=e.parent_id AND n.agent=e.agent AND e.delegation=e.agent)))`, r.Seq, r.MessageID, r.SessionID, r.RootID, r.ExecutionID, r.Agent, r.SourceNamed, r.AttemptID, r.ArgsDigest, r.RowID, r.Bytes, r.ViewDigest, r.Ward.Ward, r.Ward.Token, r.Ward.Policy, outcome).Scan(&view, &callID, &start)
	if err != nil || !view.Valid || callID == "" || !utf8.ValidString(view.String) {
		return fmt.Errorf("store: ward read receipt changed or is unavailable")
	}
	if r.Failed && view.String != WardReadFailure && view.String != WardReadDenied {
		return fmt.Errorf("store: ward read failure changed")
	}
	viewHash := sha256.Sum256([]byte(view.String))
	if hex.EncodeToString(viewHash[:]) != r.ViewDigest {
		return fmt.Errorf("store: ward read approved view changed")
	}
	args, err := persistedToolCallArgs(ctx, db, r.SessionID, r.ExecutionID, start, r.Seq, callID, "read")
	if err != nil {
		return err
	}
	argsHash := sha256.Sum256([]byte(args))
	if hex.EncodeToString(argsHash[:]) != r.ArgsDigest {
		return fmt.Errorf("store: ward read call changed")
	}
	return nil
}
