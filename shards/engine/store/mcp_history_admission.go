package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"zbot/zh/domain"
)

// validateMCPHistoryAdmission runs under the source-history write lease.
func validateMCPHistoryAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []MCPHistoryReference) error {
	if len(refs) == 0 {
		return nil
	}
	if len(refs) > 128 || attemptID == "" {
		return fmt.Errorf("MCP source history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("MCP source history has no current attempt")
	}
	var overlaps int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlaps); err != nil || overlaps != 0 {
		return fmt.Errorf("MCP source history has overlapping or newer attempts")
	}
	var total int64
	for _, r := range refs {
		total += r.Bytes
		if r.SessionID != root.SessionID || r.ExecutionID != root.ExecutionID || r.Seq <= 0 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 32*1024*1024 || total > 32*1024*1024 || len(r.Digest) != 64 || len(r.Generation) != 64 || (r.AttemptID != attemptID && r.Seq >= start) || (r.AttemptID == attemptID && r.Seq <= start) {
			return fmt.Errorf("MCP source history has an invalid boundary")
		}
		var view sql.NullString
		err := conn.QueryRowContext(ctx, `SELECT CASE WHEN h.view_bytes BETWEEN 0 AND 33554432 AND v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END FROM mcp_root_history_v3 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.agent=h.agent AND m.tool_name=h.external_name JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.execution_id=? AND h.agent=? AND h.source_named=? AND h.attempt_id=? AND h.server=? AND h.tool=? AND h.external_name=? AND h.generation=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, r.Seq, r.MessageID, r.SessionID, r.ExecutionID, r.Agent, r.SourceNamed, r.AttemptID, r.Server, r.Tool, r.ExternalName, r.Generation, r.RowID, r.Bytes, r.Digest).Scan(&view)
		if err != nil || !view.Valid {
			return fmt.Errorf("MCP source history changed or is unavailable")
		}
		digest := sha256.Sum256([]byte(view.String))
		if hex.EncodeToString(digest[:]) != r.Digest {
			return fmt.Errorf("MCP source history changed after loading")
		}
	}
	return ctx.Err()
}
