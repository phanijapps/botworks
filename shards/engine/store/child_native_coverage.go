package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ChildNativeCoverage is a conservative signal; an unmarked child may have
// passed source-derived text to another child or the root without a tool row.
type ChildNativeCoverage struct {
	Recipients         []ChildMCPRecipient
	Unmarked           bool
	FirstUnrecordedSeq int64
}

func childNativeExecutionCoverage(ctx context.Context, tx *sql.Tx, sessionID, rootID string, mcp ChildMCPCoverage, nodes map[string]childMCPNode) (ChildNativeCoverage, error) {
	out := ChildNativeCoverage{Recipients: mcp.Recipients, Unmarked: mcp.Unmarked}
	if len(out.Recipients) > 10000 {
		return out, fmt.Errorf("child native coverage exceeds safety limits")
	}
	for _, recipient := range out.Recipients {
		if len(recipient.Origins) == 0 || len(recipient.Origins) > 15 {
			return out, fmt.Errorf("child native recipient chain is invalid")
		}
		for _, actor := range recipient.Origins {
			node, ok := nodes[actor.ExecutionID]
			if !ok {
				out.Unmarked = true
				continue
			}
			if node.parent != actor.ParentID || node.agent != actor.Agent || node.root != rootID || node.attempt != recipient.AttemptID {
				return out, fmt.Errorf("child native recipient identity changed")
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END,m.seq,COALESCE(m.content,'') FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id LEFT JOIN guarded_child_native_fetch_v1 h ON h.message_id=m.id AND h.session_id=m.session_id AND h.execution_id=m.execution_id WHERE m.session_id=? AND m.execution_id!=? AND m.role='tool' AND m.tool_name='karta_fetch_url' AND h.message_id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id) ORDER BY m.seq LIMIT 129`, sessionID, rootID)
	if err != nil {
		return out, err
	}
	var missing []struct {
		id  string
		seq int64
	}
	for rows.Next() {
		var id, content string
		var seq int64
		if err = rows.Scan(&id, &seq, &content); err != nil {
			_ = rows.Close()
			return out, err
		}
		if id == "" || seq <= 0 || len(missing) >= 128 {
			_ = rows.Close()
			return out, fmt.Errorf("child native history exceeds coverage limits")
		}
		if nonSourceNativeFetch(content) {
			continue
		}
		missing = append(missing, struct {
			id  string
			seq int64
		}{id, seq})
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	for _, item := range missing {
		valid, err := validNativeFetchRefusal(ctx, tx, sessionID, rootID, item.id, item.seq)
		if err != nil {
			return out, err
		}
		if !valid {
			out.FirstUnrecordedSeq = item.seq
			break
		}
	}
	return out, nil
}
