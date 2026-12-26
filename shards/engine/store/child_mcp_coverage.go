package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ChildMCPRecipient records a potentially source-consuming child chain.
type ChildMCPRecipient struct {
	Origins      []FeedOriginActor
	AttemptID    string
	AttemptStart int64
}

// ChildMCPCoverage describes whether every retained child has a host-issued
// MCP or tool-free marker and whether an MCP tool result lacks an occurrence.
type ChildMCPCoverage struct {
	Recipients         []ChildMCPRecipient
	Unmarked           bool
	FirstUnrecordedSeq int64
}

func childMCPExecutionCoverage(ctx context.Context, tx *sql.Tx, sessionID, rootID string, nodes map[string]childMCPNode) (ChildMCPCoverage, error) {
	var out ChildMCPCoverage
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(e.id AS BLOB))<=512 THEN e.id ELSE '' END,CASE WHEN length(CAST(COALESCE(e.parent_id,'') AS BLOB))<=512 THEN COALESCE(e.parent_id,'') ELSE '' END,CASE WHEN length(CAST(e.agent AS BLOB))<=256 THEN e.agent ELSE '' END,CASE WHEN length(CAST(e.delegation AS BLOB))<=256 THEN e.delegation ELSE '' END,CASE WHEN f.execution_id IS NULL THEN 0 ELSE 1 END,CASE WHEN f.execution_id IS NOT NULL AND f.session_id=e.session_id AND f.parent_id=e.parent_id AND f.agent=e.agent AND e.delegation=e.agent AND f.kind='intent-analysis' THEN 1 ELSE 0 END,EXISTS(SELECT 1 FROM synthesis_attempts st WHERE st.execution_id=e.id),EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!=''))),COALESCE(a.start_seq,0) FROM executions e LEFT JOIN guarded_toolfree_children_v1 f ON f.execution_id=e.id LEFT JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=e.id AND c.session_id=e.session_id LEFT JOIN goal_attempts a ON a.id=c.attempt_id AND a.session_id=e.session_id AND a.execution_id=? WHERE e.session_id=? AND e.id!=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id) LIMIT 10001`, rootID, sessionID, rootID)
	if err != nil {
		return out, err
	}
	var count int
	for rows.Next() {
		var id, parent, agent, delegation string
		var toolfree, validFree, synthesis, hasTool bool
		var start int64
		if err = rows.Scan(&id, &parent, &agent, &delegation, &toolfree, &validFree, &synthesis, &hasTool, &start); err != nil {
			_ = rows.Close()
			return out, err
		}
		count++
		if count > 10000 || id == "" || parent == "" || agent == "" || delegation == "" {
			_ = rows.Close()
			return out, fmt.Errorf("child MCP coverage identity is invalid")
		}
		if toolfree {
			if !validFree || parent != rootID {
				_ = rows.Close()
				return out, fmt.Errorf("tool-free child identity changed")
			}

			if hasTool {
				_ = rows.Close()
				return out, fmt.Errorf("tool-free child contains tool activity")
			}
			continue
		}
		if synthesis {
			if parent != rootID || delegation != "synthesis-retry" || hasTool {
				_ = rows.Close()
				return out, fmt.Errorf("synthesis child identity changed")
			}
			continue
		}
		node, ok := nodes[id]
		if !ok {
			out.Unmarked = true
			continue
		}
		if start <= 0 {
			_ = rows.Close()
			return out, fmt.Errorf("child MCP attempt is unavailable")
		}
		origins, e := childMCPOrigins(nodes, rootID, MCPHistoryReference{ExecutionID: id, Agent: agent, AttemptID: node.attempt})
		if e != nil {
			_ = rows.Close()
			return out, e
		}
		out.Recipients = append(out.Recipients, ChildMCPRecipient{Origins: origins, AttemptID: node.attempt, AttemptStart: start})
	}
	if err = rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()
	var orphan bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM guarded_toolfree_children_v1 f LEFT JOIN executions e ON e.id=f.execution_id WHERE f.session_id=? AND e.id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=f.session_id AND r.execution_id=f.execution_id))`, sessionID).Scan(&orphan); err != nil {
		return out, err
	}
	if orphan {
		return out, fmt.Errorf("tool-free child execution is unavailable")
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MIN(m.seq),0) FROM messages m JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=m.execution_id AND c.session_id=m.session_id LEFT JOIN guarded_child_mcp_history_v1 h ON h.message_id=m.id WHERE m.session_id=? AND m.role='tool' AND m.tool_name LIKE 'mcp\_%' ESCAPE '\'`+nonSourceMCPCondition+` AND h.message_id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id)`, append([]any{sessionID}, nonSourceMCPResults()...)...).Scan(&out.FirstUnrecordedSeq)
	return out, err
}
