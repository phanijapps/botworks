package store

import (
	"context"
	"database/sql"
	"fmt"

	"zbot/zh/domain"
)

// validateChildControlAdmission checks occurrences, source ancestry and prior
// child coverage while the source lease is held. Policy remains the caller's.
func validateChildControlAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []ChildControlHistoryReference, verifyCoverage bool) error {
	if len(refs) == 0 && !verifyCoverage {
		return nil
	}
	if len(refs) > 128 || attemptID == "" {
		return fmt.Errorf("child control history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("child control history has no current attempt")
	}
	var overlapping int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlapping); err != nil || overlapping != 0 {
		return fmt.Errorf("child control history has overlapping or newer attempts")
	}
	known := make(map[string]int64, len(refs))
	for _, item := range refs {
		r := item.Reference
		if item.RootExecutionID != root.ExecutionID || r.SessionID != root.SessionID || r.ExecutionID == "" || r.ExecutionID == root.ExecutionID || !r.SourceNamed || r.Seq <= 0 || r.Bytes < 0 || r.Bytes > 8192 || len(item.Origins) == 0 || len(item.Origins) > 15 || (r.AttemptID != attemptID && r.Seq >= start) || (r.AttemptID == attemptID && r.Seq <= start) {
			return fmt.Errorf("child control history has an invalid boundary")
		}
		if err := validateChildControlReference(ctx, conn, item); err != nil {
			return err
		}
		if _, exists := known[r.MessageID]; exists {
			return fmt.Errorf("child control history has duplicate receipts")
		}
		known[r.MessageID] = r.Seq
	}
	if !verifyCoverage {
		return ctx.Err()
	}
	var unknown bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions e WHERE e.session_id=? AND e.id!=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id) AND NOT EXISTS(SELECT 1 FROM guarded_child_control_audits_v1 n JOIN guarded_child_native_audits_v1 c ON c.execution_id=n.execution_id AND c.session_id=n.session_id AND c.root_execution_id=n.root_execution_id AND c.parent_id=n.parent_id AND c.agent=n.agent AND c.attempt_id=n.attempt_id JOIN guarded_child_mcp_audits_v1 mcp ON mcp.execution_id=n.execution_id AND mcp.session_id=n.session_id AND mcp.root_execution_id=n.root_execution_id AND mcp.parent_id=n.parent_id AND mcp.agent=n.agent AND mcp.attempt_id=n.attempt_id JOIN goal_attempts a ON a.id=n.attempt_id AND a.session_id=n.session_id AND a.execution_id=n.root_execution_id WHERE n.execution_id=e.id AND n.session_id=e.session_id AND n.root_execution_id=? AND n.parent_id=e.parent_id AND n.agent=e.agent AND e.delegation=e.agent) AND NOT EXISTS(SELECT 1 FROM guarded_toolfree_children_v1 f WHERE f.execution_id=e.id AND f.session_id=e.session_id AND f.parent_id=e.parent_id AND f.agent=e.agent AND e.delegation=e.agent AND f.kind='intent-analysis' AND e.parent_id=? AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!='')))) AND NOT (e.parent_id=? AND e.delegation='synthesis-retry' AND EXISTS(SELECT 1 FROM synthesis_attempts s WHERE s.execution_id=e.id) AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!='')))))`, root.SessionID, root.ExecutionID, root.ExecutionID, root.ExecutionID, root.ExecutionID).Scan(&unknown)
	if err != nil {
		return err
	}
	if unknown {
		return fmt.Errorf("child control history lacks guarded coverage")
	}
	rows, err := conn.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END,m.seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id WHERE m.session_id=? AND m.execution_id!=? AND m.seq<? AND m.role='tool' AND m.tool_name IN ('echo','clock.now') AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id) ORDER BY m.seq LIMIT 129`, root.SessionID, root.ExecutionID, start)
	if err != nil {
		return err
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
		if count > 128 || id == "" || seq <= 0 || known[id] != seq {
			return fmt.Errorf("earlier child control result lacks a source receipt")
		}
	}
	return rows.Err()
}
