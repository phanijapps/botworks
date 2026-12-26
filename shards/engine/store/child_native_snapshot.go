package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"zbot/zh/domain"
)

// ChildNativeFetchHistoryReference identifies a fetch and its guarded ancestry.
type ChildNativeFetchHistoryReference struct {
	Reference       NativeFetchHistoryReference
	RootExecutionID string
	Origins         []FeedOriginActor
}

// childNativeFetchSnapshot returns host-marked source identities and audit
// nodes without sending source text or arguments outside the store.
func childNativeFetchSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string, mcpNodes map[string]childMCPNode) ([]ChildNativeFetchHistoryReference, map[string]childMCPNode, error) {
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(a.execution_id AS BLOB))<=512 THEN a.execution_id ELSE '' END,CASE WHEN length(CAST(a.parent_id AS BLOB))<=512 THEN a.parent_id ELSE '' END,CASE WHEN length(CAST(a.agent AS BLOB))<=256 THEN a.agent ELSE '' END,CASE WHEN length(CAST(a.root_execution_id AS BLOB))<=512 THEN a.root_execution_id ELSE '' END,CASE WHEN length(CAST(a.attempt_id AS BLOB))<=512 THEN a.attempt_id ELSE '' END,CASE WHEN e.id IS NOT NULL AND e.session_id=a.session_id AND e.parent_id=a.parent_id AND e.agent=a.agent AND e.delegation=a.agent THEN 1 ELSE 0 END FROM guarded_child_native_audits_v1 a LEFT JOIN executions e ON e.id=a.execution_id WHERE a.session_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id) LIMIT 10001`, sessionID)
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
		if len(nodes) >= 10000 || id == "" || n.parent == "" || n.agent == "" || n.root != rootID || n.attempt == "" || !valid || mcpNodes[id] != n {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child native audit identity changed")
		}
		nodes[id] = n
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, nil, err
	}
	var invalidRoot bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM guarded_child_native_fetch_v1 h WHERE h.session_id=? AND (h.root_execution_id!=? OR EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=h.session_id AND r.execution_id=h.execution_id)))`, sessionID, rootID).Scan(&invalidRoot); err != nil {
		return nil, nil, err
	}
	if invalidRoot {
		return nil, nil, fmt.Errorf("child native source root changed or was retired")
	}
	rows, err = tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.execution_id AS BLOB))<=512 THEN h.execution_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,CASE WHEN length(CAST(h.args_digest AS BLOB))=64 THEN h.args_digest ELSE '' END,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,CASE WHEN length(CAST(h.fetched_at AS BLOB))<=64 THEN h.fetched_at ELSE '' END,h.reusable,h.view_rowid,h.view_bytes,COALESCE(m.seq,0),CASE WHEN length(CAST(w.ward AS BLOB))<=256 THEN w.ward ELSE NULL END,CASE WHEN length(CAST(w.token AS BLOB))<=64 THEN w.token ELSE NULL END,CASE WHEN length(CAST(w.policy AS BLOB))<=64 THEN w.policy ELSE NULL END FROM guarded_child_native_fetch_v1 h LEFT JOIN messages m ON m.id=h.message_id LEFT JOIN native_fetch_ward_v1 w ON w.message_id=h.message_id AND w.session_id=h.session_id WHERE h.session_id=? AND h.root_execution_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, nil, err
	}
	var refs []ChildNativeFetchHistoryReference
	var total int64
	for rows.Next() {
		var item ChildNativeFetchHistoryReference
		r := &item.Reference
		var ward, token, policy sql.NullString
		r.SessionID, r.SourceNamed, item.RootExecutionID = sessionID, true, rootID
		if err = rows.Scan(&r.MessageID, &r.ExecutionID, &r.Agent, &r.AttemptID, &r.ArgsDigest, &r.ViewDigest, &r.FetchedAt, &r.Reusable, &r.RowID, &r.Bytes, &r.Seq, &ward, &token, &policy); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		if len(refs) >= 128 || r.MessageID == "" || r.ExecutionID == "" || r.Agent == "" || r.AttemptID == "" || len(r.ArgsDigest) != 64 || len(r.ViewDigest) != 64 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 32*1024*1024 || r.Seq <= 0 || len(r.FetchedAt) > 64 {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child native fetch receipt is invalid")
		}
		if !ward.Valid || !token.Valid || !policy.Valid {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child native fetch ward provenance is unavailable")
		}
		r.Ward = domain.WardSourceIdentity{Ward: ward.String, Token: token.String, Policy: policy.String}
		if !validNativeWardIdentity(r.Ward) {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child native fetch ward provenance is invalid")
		}
		total += r.Bytes
		if total > 32*1024*1024 {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child native fetch history exceeds safety limits")
		}
		if _, err = time.Parse(time.RFC3339Nano, r.FetchedAt); err != nil {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("child native fetch time is invalid")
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
		if err = validateChildNativeFetchReference(ctx, tx, item); err != nil {
			return nil, nil, err
		}
	}
	return refs, nodes, nil
}

func validateChildNativeFetchReference(ctx context.Context, db queryer, item ChildNativeFetchHistoryReference) error {
	r := item.Reference
	current := r.ExecutionID
	for i, actor := range item.Origins {
		if actor.ExecutionID != current || actor.Agent == "" || actor.Depth != len(item.Origins)-i {
			return fmt.Errorf("child native source chain is invalid")
		}
		var parent, agent string
		err := db.QueryRowContext(ctx, `SELECT a.parent_id,a.agent FROM guarded_child_native_audits_v1 a JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=a.execution_id AND c.session_id=a.session_id AND c.root_execution_id=a.root_execution_id AND c.parent_id=a.parent_id AND c.agent=a.agent AND c.attempt_id=a.attempt_id JOIN executions e ON e.id=a.execution_id AND e.session_id=a.session_id AND e.parent_id=a.parent_id AND e.agent=a.agent AND e.delegation=a.agent WHERE a.execution_id=? AND a.session_id=? AND a.root_execution_id=? AND a.attempt_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=a.session_id AND r.execution_id=a.execution_id)`, current, r.SessionID, item.RootExecutionID, r.AttemptID).Scan(&parent, &agent)
		if err != nil || parent != actor.ParentID || agent != actor.Agent {
			return fmt.Errorf("child native source chain changed")
		}
		current = parent
	}
	if len(item.Origins) == 0 || current != item.RootExecutionID || item.Origins[0].Agent != r.Agent {
		return fmt.Errorf("child native source chain is incomplete")
	}
	var view sql.NullString
	var callID string
	var start int64
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN h.view_bytes BETWEEN 0 AND 33554432 AND v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END,COALESCE(m.tool_call_id,''),a.start_seq FROM guarded_child_native_fetch_v1 h JOIN messages m ON m.id=h.message_id AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.seq=? AND m.role='tool' AND m.agent=h.agent AND m.tool_name='karta_fetch_url' JOIN goal_attempts a ON a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.root_execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) JOIN source_reuse_metadata s ON s.message_id=h.message_id AND s.fetched_at=h.fetched_at AND s.reusable=h.reusable JOIN native_fetch_ward_v1 w ON w.message_id=h.message_id AND w.session_id=h.session_id JOIN sessions sess ON sess.id=h.session_id AND COALESCE(sess.ward,'')=w.ward LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.message_id=? AND h.session_id=? AND h.root_execution_id=? AND h.execution_id=? AND h.agent=? AND h.attempt_id=? AND h.args_digest=? AND h.fetched_at=? AND h.reusable=? AND h.view_rowid=? AND h.view_bytes=? AND h.view_digest=? AND w.ward=? AND w.token=? AND w.policy=? AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)`, r.Seq, r.MessageID, r.SessionID, item.RootExecutionID, r.ExecutionID, r.Agent, r.AttemptID, r.ArgsDigest, r.FetchedAt, r.Reusable, r.RowID, r.Bytes, r.ViewDigest, r.Ward.Ward, r.Ward.Token, r.Ward.Policy).Scan(&view, &callID, &start)
	if err != nil || !view.Valid || callID == "" {
		return fmt.Errorf("child native fetch receipt or ward binding changed or is unavailable")
	}
	viewHash := sha256.Sum256([]byte(view.String))
	if hex.EncodeToString(viewHash[:]) != r.ViewDigest {
		return fmt.Errorf("child native fetch view changed")
	}
	args, err := nativeFetchCallArgs(ctx, db, r.SessionID, r.ExecutionID, start, r.Seq, callID)
	if err != nil {
		return err
	}
	argsHash := sha256.Sum256([]byte(args))
	if hex.EncodeToString(argsHash[:]) != r.ArgsDigest {
		return fmt.Errorf("child native fetch call changed")
	}
	return nil
}
