package store

import (
	"context"
	"database/sql"
	"fmt"
)

// WardReadOccurrence combines a saved read identity with the host-recorded
// child chain. Neither this snapshot nor the chain authorizes replay.
type WardReadOccurrence struct {
	Reference WardReadHistoryReference
	Origins   []FeedOriginActor
}

func wardReadSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string, nodes map[string]childMCPNode) ([]WardReadOccurrence, error) {
	var invalid bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ward_read_history_v1 h WHERE h.session_id=? AND (h.root_id!=? OR EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=h.session_id AND r.execution_id=h.execution_id)))`, sessionID, rootID).Scan(&invalid); err != nil || invalid {
		return nil, fmt.Errorf("ward read history has an invalid root")
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.execution_id AS BLOB))<=512 THEN h.execution_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,h.source_named,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,CASE WHEN length(CAST(h.args_digest AS BLOB))=64 THEN h.args_digest ELSE '' END,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,h.view_rowid,h.view_bytes,COALESCE(m.seq,0),CASE WHEN length(CAST(h.ward AS BLOB))<=256 THEN h.ward ELSE '' END,CASE WHEN length(CAST(h.ward_token AS BLOB))<=64 THEN h.ward_token ELSE '' END,CASE WHEN length(CAST(h.ward_policy AS BLOB))<=64 THEN h.ward_policy ELSE '' END,h.outcome FROM ward_read_history_v1 h LEFT JOIN messages m ON m.id=h.message_id WHERE h.session_id=? AND h.root_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, err
	}
	var result []WardReadOccurrence
	var total int64
	for rows.Next() {
		var item WardReadOccurrence
		var outcome string
		r := &item.Reference
		r.SessionID, r.RootID = sessionID, rootID
		if err = rows.Scan(&r.MessageID, &r.ExecutionID, &r.Agent, &r.SourceNamed, &r.AttemptID, &r.ArgsDigest, &r.ViewDigest, &r.RowID, &r.Bytes, &r.Seq, &r.Ward.Ward, &r.Ward.Token, &r.Ward.Policy, &outcome); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if (outcome != "success" && outcome != "failed") || len(result) >= 128 || r.MessageID == "" || r.ExecutionID == "" || r.Agent == "" || r.AttemptID == "" || r.Bytes < 0 || r.Bytes > 32*1024*1024 || total > 32*1024*1024-r.Bytes {
			_ = rows.Close()
			return nil, fmt.Errorf("ward read history exceeds safety limits or is invalid")
		}
		total += r.Bytes
		r.Failed = outcome == "failed"
		if r.ExecutionID != rootID {
			item.Origins, err = childMCPOrigins(nodes, rootID, MCPHistoryReference{ExecutionID: r.ExecutionID, Agent: r.Agent, AttemptID: r.AttemptID})
			if err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("ward read ancestry unavailable: %w", err)
			}
		}
		result = append(result, item)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	for _, item := range result {
		if err = validateWardReadHistory(ctx, tx, item.Reference); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// firstUnrecordedWardRead detects historical tool results that may have been
// repeated in later assistant text. A tool name alone does not prove origin.
func firstUnrecordedWardRead(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, sessionID, rootID string, before int64, refs []WardReadHistoryReference) (int64, error) {
	known := make(map[string]int64, len(refs))
	for _, ref := range refs {
		known[ref.MessageID] = ref.Seq
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END,m.seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id WHERE m.session_id=? AND m.role='tool' AND m.tool_name='read' AND m.seq<? AND (m.execution_id=? OR (e.parent_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id))) ORDER BY m.seq LIMIT 129`, sessionID, before, rootID)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var first int64
	count := 0
	for rows.Next() {
		var id string
		var seq int64
		if err = rows.Scan(&id, &seq); err != nil {
			return 0, err
		}
		count++
		if count > 128 || id == "" || seq <= 0 {
			return 0, fmt.Errorf("ward read history exceeds coverage limits")
		}
		if known[id] != seq && first == 0 {
			first = seq
		}
	}
	return first, rows.Err()
}
