package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
)

type childMCPNode struct{ parent, agent, root, attempt string }

// childMCPHistorySnapshot restores marked child sources in the same snapshot
// as root history. It never returns source bodies outside the store.
func childMCPHistorySnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string, maxCount int, maxBytes int64) ([]ChildMCPHistoryReference, map[string]childMCPNode, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(c.execution_id AS BLOB))<=512 THEN c.execution_id ELSE '' END,CASE WHEN length(CAST(c.parent_id AS BLOB))<=512 THEN c.parent_id ELSE '' END,CASE WHEN length(CAST(c.agent AS BLOB))<=256 THEN c.agent ELSE '' END,CASE WHEN length(CAST(c.root_execution_id AS BLOB))<=512 THEN c.root_execution_id ELSE '' END,CASE WHEN length(CAST(c.attempt_id AS BLOB))<=512 THEN c.attempt_id ELSE '' END,CASE WHEN e.id IS NOT NULL AND e.session_id=c.session_id AND e.parent_id=c.parent_id AND e.agent=c.agent AND e.delegation=c.agent THEN 1 ELSE 0 END FROM guarded_child_mcp_audits_v1 c LEFT JOIN executions e ON e.id=c.execution_id WHERE c.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=c.session_id AND r.execution_id=c.execution_id) LIMIT 10001`, sessionID)
	if err != nil {
		return nil, nil, err
	}
	nodes := make(map[string]childMCPNode)
	for rows.Next() {
		var id string
		var n childMCPNode
		var valid bool
		if err = rows.Scan(&id, &n.parent, &n.agent, &n.root, &n.attempt, &valid); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		if len(nodes) >= 10000 || !valid || id == "" || n.parent == "" || n.agent == "" || n.root != rootID || n.attempt == "" {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child MCP audit identity is invalid")
		}
		nodes[id] = n
	}
	if err = rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, err
	}
	_ = rows.Close()
	var invalidRoot bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM guarded_child_mcp_history_v1 WHERE session_id=? AND root_execution_id!=?)`, sessionID, rootID).Scan(&invalidRoot); err != nil {
		return nil, nil, err
	}
	if invalidRoot {
		return nil, nil, fmt.Errorf("child MCP source root changed")
	}
	var count, total int64
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(view_bytes),0) FROM (SELECT view_bytes FROM guarded_child_mcp_history_v1 WHERE session_id=? AND root_execution_id=? LIMIT 129)`, sessionID, rootID).Scan(&count, &total); err != nil {
		return nil, nil, err
	}
	if count > int64(maxCount) || total < 0 || total > maxBytes {
		return nil, nil, fmt.Errorf("child MCP history exceeds safety limits")
	}
	if count == 0 {
		return nil, nodes, nil
	}
	sources, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.execution_id AS BLOB))<=512 THEN h.execution_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,CASE WHEN length(CAST(h.server AS BLOB))<=256 THEN h.server ELSE '' END,CASE WHEN length(CAST(h.tool AS BLOB))<=256 THEN h.tool ELSE '' END,CASE WHEN length(CAST(h.external_name AS BLOB))<=64 THEN h.external_name ELSE '' END,CASE WHEN length(CAST(h.generation AS BLOB))=64 THEN h.generation ELSE '' END,h.view_rowid,h.view_bytes,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,COALESCE(m.seq,0),CASE WHEN h.view_bytes BETWEEN 0 AND 33554432 AND m.role='tool' AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.agent=h.agent AND m.tool_name=h.external_name AND EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.root_execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)) AND v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END FROM guarded_child_mcp_history_v1 h LEFT JOIN messages m ON m.id=h.message_id LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.session_id=? AND h.root_execution_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = sources.Close() }()
	var result []ChildMCPHistoryReference
	for sources.Next() {
		var item ChildMCPHistoryReference
		var view sql.NullString
		r := &item.Reference
		r.SessionID, r.SourceNamed, item.RootExecutionID = sessionID, true, rootID
		if err = sources.Scan(&r.MessageID, &r.ExecutionID, &r.Agent, &r.AttemptID, &r.Server, &r.Tool, &r.ExternalName, &r.Generation, &r.RowID, &r.Bytes, &r.Digest, &r.Seq, &view); err != nil {
			return nil, nil, err
		}
		if len(result) >= maxCount || r.MessageID == "" || r.ExecutionID == "" || r.Agent == "" || r.AttemptID == "" || r.Server == "" || r.Tool == "" || !strings.HasPrefix(r.ExternalName, "mcp_") || len(r.Generation) != 64 || len(r.Digest) != 64 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > maxBytes || r.Seq <= 0 || !view.Valid {
			return nil, nil, fmt.Errorf("child MCP source history is missing or invalid")
		}
		if _, err = hex.DecodeString(r.Generation); err != nil {
			return nil, nil, fmt.Errorf("child MCP source generation is invalid")
		}
		digest := sha256.Sum256([]byte(view.String))
		if hex.EncodeToString(digest[:]) != r.Digest {
			return nil, nil, fmt.Errorf("child MCP source history changed")
		}
		item.Origins, err = childMCPOrigins(nodes, rootID, *r)
		if err != nil {
			return nil, nil, err
		}
		result = append(result, item)
	}
	return result, nodes, sources.Err()
}

func childMCPOrigins(nodes map[string]childMCPNode, rootID string, ref MCPHistoryReference) ([]FeedOriginActor, error) {
	var origins []FeedOriginActor
	seen := make(map[string]bool)
	current := ref.ExecutionID
	for current != rootID {
		if current == "" || seen[current] || len(origins) >= 15 {
			return nil, fmt.Errorf("child MCP ancestry is invalid")
		}
		seen[current] = true
		node, ok := nodes[current]
		if !ok || node.root != rootID || node.attempt != ref.AttemptID || node.parent == "" {
			return nil, fmt.Errorf("child MCP ancestry is unavailable")
		}
		origins = append(origins, FeedOriginActor{ExecutionID: current, ParentID: node.parent, Agent: node.agent})
		current = node.parent
	}
	if len(origins) == 0 || origins[0].Agent != ref.Agent {
		return nil, fmt.Errorf("child MCP source agent changed")
	}
	for i := range origins {
		origins[i].Depth = len(origins) - i
	}
	return origins, nil
}
