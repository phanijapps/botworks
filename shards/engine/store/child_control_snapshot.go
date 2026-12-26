package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
)

// ChildControlHistoryReference binds one builtin occurrence to its guarded
// source ancestry. The view's contents and arguments remain in the store.
type ChildControlHistoryReference struct {
	Reference       ControlHistoryReference
	RootExecutionID string
	Origins         []FeedOriginActor
}

func childControlSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string, nativeNodes map[string]childMCPNode) ([]ChildControlHistoryReference, map[string]childMCPNode, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(a.execution_id AS BLOB))<=512 THEN a.execution_id ELSE '' END,CASE WHEN length(CAST(a.parent_id AS BLOB))<=512 THEN a.parent_id ELSE '' END,CASE WHEN length(CAST(a.agent AS BLOB))<=256 THEN a.agent ELSE '' END,CASE WHEN length(CAST(a.root_execution_id AS BLOB))<=512 THEN a.root_execution_id ELSE '' END,CASE WHEN length(CAST(a.attempt_id AS BLOB))<=512 THEN a.attempt_id ELSE '' END,CASE WHEN e.id IS NOT NULL AND e.session_id=a.session_id AND e.parent_id=a.parent_id AND e.agent=a.agent AND e.delegation=a.agent THEN 1 ELSE 0 END FROM guarded_child_control_audits_v1 a LEFT JOIN executions e ON e.id=a.execution_id WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id) LIMIT 10001`, sessionID)
	if err != nil {
		return nil, nil, err
	}
	nodes := make(map[string]childMCPNode)
	for rows.Next() {
		var id string
		var node childMCPNode
		var valid bool
		if err = rows.Scan(&id, &node.parent, &node.agent, &node.root, &node.attempt, &valid); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		if len(nodes) >= 10000 || id == "" || node.parent == "" || node.agent == "" || node.root != rootID || node.attempt == "" || !valid || nativeNodes[id] != node {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child control audit identity changed")
		}
		nodes[id] = node
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, nil, err
	}
	var invalid bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM guarded_child_control_history_v1 h WHERE h.session_id=? AND (h.root_execution_id!=? OR EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=h.session_id AND r.execution_id=h.execution_id)))`, sessionID, rootID).Scan(&invalid); err != nil || invalid {
		return nil, nil, fmt.Errorf("child control source root changed or was retired")
	}
	rows, err = tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.execution_id AS BLOB))<=512 THEN h.execution_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,CASE WHEN length(CAST(h.class AS BLOB))<=64 THEN h.class ELSE '' END,CASE WHEN length(CAST(h.args_digest AS BLOB))=64 THEN h.args_digest ELSE '' END,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,h.view_rowid,h.view_bytes,COALESCE(m.seq,0) FROM guarded_child_control_history_v1 h LEFT JOIN messages m ON m.id=h.message_id WHERE h.session_id=? AND h.root_execution_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, nil, err
	}
	var refs []ChildControlHistoryReference
	for rows.Next() {
		var item ChildControlHistoryReference
		r := &item.Reference
		r.SessionID, r.SourceNamed, item.RootExecutionID = sessionID, true, rootID
		if err = rows.Scan(&r.MessageID, &r.ExecutionID, &r.Agent, &r.AttemptID, &r.Class, &r.ArgsDigest, &r.ViewDigest, &r.RowID, &r.Bytes, &r.Seq); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		name, _ := childControlClassTool(r.Class)
		if len(refs) >= 128 || r.MessageID == "" || r.ExecutionID == "" || r.Agent == "" || r.AttemptID == "" || name == "" || len(r.ArgsDigest) != 64 || len(r.ViewDigest) != 64 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 8192 || r.Seq <= 0 {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child control receipt is invalid")
		}
		item.Origins, err = childMCPOrigins(nodes, rootID, MCPHistoryReference{ExecutionID: r.ExecutionID, Agent: r.Agent, AttemptID: r.AttemptID})
		if err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		refs = append(refs, item)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, nil, err
	}
	for _, item := range refs {
		if err = validateChildControlReference(ctx, tx, item); err != nil {
			return nil, nil, err
		}
	}
	return refs, nodes, nil
}

func validateChildControlReference(ctx context.Context, db queryer, item ChildControlHistoryReference) error {
	r := item.Reference
	current := r.ExecutionID
	for i, actor := range item.Origins {
		if actor.ExecutionID != current || actor.Agent == "" || actor.Depth != len(item.Origins)-i {
			return fmt.Errorf("child control source chain is invalid")
		}
		var parent, agent string
		err := db.QueryRowContext(ctx, `SELECT a.parent_id,a.agent FROM guarded_child_control_audits_v1 a JOIN guarded_child_native_audits_v1 n ON n.execution_id=a.execution_id AND n.session_id=a.session_id AND n.root_execution_id=a.root_execution_id AND n.parent_id=a.parent_id AND n.agent=a.agent AND n.attempt_id=a.attempt_id JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=a.execution_id AND c.session_id=a.session_id AND c.root_execution_id=a.root_execution_id AND c.parent_id=a.parent_id AND c.agent=a.agent AND c.attempt_id=a.attempt_id JOIN executions e ON e.id=a.execution_id AND e.session_id=a.session_id AND e.parent_id=a.parent_id AND e.agent=a.agent AND e.delegation=a.agent WHERE a.execution_id=? AND a.session_id=? AND a.root_execution_id=? AND a.attempt_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)`, current, r.SessionID, item.RootExecutionID, r.AttemptID).Scan(&parent, &agent)
		if err != nil || parent != actor.ParentID || agent != actor.Agent {
			return fmt.Errorf("child control source chain changed")
		}
		current = parent
	}
	if len(item.Origins) == 0 || current != item.RootExecutionID || item.Origins[0].Agent != r.Agent {
		return fmt.Errorf("child control source chain is incomplete")
	}
	name, refusal := childControlClassTool(r.Class)
	var view sql.NullString
	var callID string
	var start int64
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN h.view_bytes BETWEEN 0 AND 8192 AND v.rowid=h.view_rowid AND v.readable=? AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END,COALESCE(m.tool_call_id,''),a.start_seq FROM guarded_child_control_history_v1 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.agent=h.agent AND m.tool_name=? JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.root_execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.root_execution_id=? AND h.execution_id=? AND h.agent=? AND h.attempt_id=? AND h.class=? AND h.args_digest=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, !refusal, r.Seq, name, r.MessageID, r.SessionID, item.RootExecutionID, r.ExecutionID, r.Agent, r.AttemptID, r.Class, r.ArgsDigest, r.RowID, r.Bytes, r.ViewDigest).Scan(&view, &callID, &start)
	if err != nil || !view.Valid || callID == "" || name == "" || (refusal && view.String != ControlRefusal) {
		return fmt.Errorf("child control receipt changed or is unavailable")
	}
	viewHash := sha256.Sum256([]byte(view.String))
	if hex.EncodeToString(viewHash[:]) != r.ViewDigest {
		return fmt.Errorf("child control view changed")
	}
	args, err := persistedToolCallArgs(ctx, db, r.SessionID, r.ExecutionID, start, r.Seq, callID, name)
	if err != nil {
		return err
	}
	argsHash := sha256.Sum256([]byte(args))
	if hex.EncodeToString(argsHash[:]) != r.ArgsDigest {
		return fmt.Errorf("child control call changed")
	}
	return nil
}
