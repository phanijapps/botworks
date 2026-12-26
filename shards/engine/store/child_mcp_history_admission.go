package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"zbot/zh/domain"
)

// validateChildMCPHistoryAdmission checks each source and its marked ancestry
// while the caller holds the same SQLite lease used to bind the model request.
func validateChildMCPHistoryAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []ChildMCPHistoryReference) error {
	if len(refs) == 0 {
		return nil
	}
	if len(refs) > 128 || attemptID == "" {
		return fmt.Errorf("child MCP history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("child MCP history has no current attempt")
	}
	var overlaps int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlaps); err != nil || overlaps != 0 {
		return fmt.Errorf("child MCP history has overlapping or newer attempts")
	}
	var total int64
	for _, item := range refs {
		r := item.Reference
		total += r.Bytes
		if item.RootExecutionID != root.ExecutionID || r.SessionID != root.SessionID || r.ExecutionID == root.ExecutionID || !r.SourceNamed || r.Seq <= 0 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 32*1024*1024 || total > 32*1024*1024 || len(r.Digest) != 64 || len(r.Generation) != 64 || len(item.Origins) == 0 || len(item.Origins) > 15 || (r.AttemptID != attemptID && r.Seq >= start) || (r.AttemptID == attemptID && r.Seq <= start) {
			return fmt.Errorf("child MCP history has an invalid boundary")
		}
		current := r.ExecutionID
		for i, origin := range item.Origins {
			if origin.ExecutionID != current || origin.Agent == "" || origin.Depth != len(item.Origins)-i {
				return fmt.Errorf("child MCP source chain is invalid")
			}
			var parent, agent string
			err := conn.QueryRowContext(ctx, `SELECT c.parent_id,c.agent FROM guarded_child_mcp_audits_v1 c JOIN executions e ON e.id=c.execution_id AND e.session_id=c.session_id AND e.parent_id=c.parent_id AND e.agent=c.agent AND e.delegation=c.agent WHERE c.execution_id=? AND c.session_id=? AND c.root_execution_id=? AND c.attempt_id=?`, current, r.SessionID, root.ExecutionID, r.AttemptID).Scan(&parent, &agent)
			if err != nil || parent != origin.ParentID || agent != origin.Agent {
				return fmt.Errorf("child MCP source chain changed")
			}
			current = parent
		}
		if current != root.ExecutionID || item.Origins[0].Agent != r.Agent {
			return fmt.Errorf("child MCP source chain is incomplete")
		}
		var view sql.NullString
		err := conn.QueryRowContext(ctx, `SELECT CASE WHEN h.view_bytes BETWEEN 0 AND 33554432 AND v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END FROM guarded_child_mcp_history_v1 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.agent=h.agent AND m.tool_name=h.external_name JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.root_execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.root_execution_id=? AND h.execution_id=? AND h.agent=? AND h.attempt_id=? AND h.server=? AND h.tool=? AND h.external_name=? AND h.generation=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, r.Seq, r.MessageID, r.SessionID, item.RootExecutionID, r.ExecutionID, r.Agent, r.AttemptID, r.Server, r.Tool, r.ExternalName, r.Generation, r.RowID, r.Bytes, r.Digest).Scan(&view)
		if err != nil || !view.Valid {
			return fmt.Errorf("child MCP history changed or is unavailable")
		}
		digest := sha256.Sum256([]byte(view.String))
		if hex.EncodeToString(digest[:]) != r.Digest {
			return fmt.Errorf("child MCP history changed after loading")
		}
	}
	return ctx.Err()
}
