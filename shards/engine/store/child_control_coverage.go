package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ChildControlCoverage records whether prior delegated builtin activity can
// be accounted for, including children without retained tool-result rows.
type ChildControlCoverage struct {
	Recipients         []ChildMCPRecipient
	Unmarked           bool
	FirstUnrecordedSeq int64
}

func childControlExecutionCoverage(ctx context.Context, tx *sql.Tx, sessionID, rootID string, mcp ChildMCPCoverage, nodes map[string]childMCPNode) (ChildControlCoverage, error) {
	out := ChildControlCoverage{Recipients: mcp.Recipients, Unmarked: mcp.Unmarked}
	if len(out.Recipients) > 10000 {
		return out, fmt.Errorf("child control coverage exceeds safety limits")
	}
	for _, recipient := range out.Recipients {
		if len(recipient.Origins) == 0 || len(recipient.Origins) > 15 {
			return out, fmt.Errorf("child control recipient chain is invalid")
		}
		for _, actor := range recipient.Origins {
			node, ok := nodes[actor.ExecutionID]
			if !ok {
				out.Unmarked = true
				continue
			}
			if node.parent != actor.ParentID || node.agent != actor.Agent || node.root != rootID || node.attempt != recipient.AttemptID {
				return out, fmt.Errorf("child control recipient identity changed")
			}
		}
	}
	// Only host-recorded occurrences, including fixed refusals, count as known.
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MIN(m.seq),0) FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id LEFT JOIN guarded_child_control_history_v1 h ON h.message_id=m.id AND h.session_id=m.session_id AND h.execution_id=m.execution_id WHERE m.session_id=? AND m.execution_id!=? AND m.role='tool' AND m.tool_name IN ('echo','clock.now') AND h.message_id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id)`, sessionID, rootID).Scan(&out.FirstUnrecordedSeq)
	if err != nil {
		return out, err
	}
	return out, nil
}
