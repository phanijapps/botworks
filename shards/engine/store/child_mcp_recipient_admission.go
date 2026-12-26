package store

import (
	"context"
	"database/sql"
	"fmt"

	"zbot/zh/domain"
)

// validateChildMCPRecipientAdmission rechecks every potentially consuming
// child chain and the conservative coverage boundary under the source lease.
func validateChildMCPRecipientAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, recipients []ChildMCPRecipient, verifyCoverage bool) error {
	if len(recipients) == 0 && !verifyCoverage {
		return nil
	}
	if len(recipients) > 128 || attemptID == "" {
		return fmt.Errorf("MCP recipient history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("MCP recipient history has no current attempt")
	}
	var overlapping int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlapping); err != nil || overlapping != 0 {
		return fmt.Errorf("MCP recipient history has overlapping or newer attempts")
	}
	for _, recipient := range recipients {
		if recipient.AttemptID == "" || recipient.AttemptStart <= 0 || len(recipient.Origins) == 0 || len(recipient.Origins) > 15 {
			return fmt.Errorf("MCP recipient chain is invalid")
		}
		var actualStart int64
		if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=?`, recipient.AttemptID, root.SessionID, root.ExecutionID).Scan(&actualStart); err != nil || actualStart != recipient.AttemptStart {
			return fmt.Errorf("MCP recipient attempt changed")
		}
		current := recipient.Origins[0].ExecutionID
		for i, actor := range recipient.Origins {
			if actor.ExecutionID != current || actor.Agent == "" || actor.Depth != len(recipient.Origins)-i {
				return fmt.Errorf("MCP recipient chain is invalid")
			}
			var parent, agent string
			err := conn.QueryRowContext(ctx, `SELECT c.parent_id,c.agent FROM guarded_child_mcp_audits_v1 c JOIN executions e ON e.id=c.execution_id AND e.session_id=c.session_id AND e.parent_id=c.parent_id AND e.agent=c.agent AND e.delegation=c.agent WHERE c.execution_id=? AND c.session_id=? AND c.root_execution_id=? AND c.attempt_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=c.session_id AND r.execution_id=c.execution_id)`, current, root.SessionID, root.ExecutionID, recipient.AttemptID).Scan(&parent, &agent)
			if err != nil || parent != actor.ParentID || agent != actor.Agent {
				return fmt.Errorf("MCP recipient chain changed")
			}
			current = parent
		}
		if current != root.ExecutionID {
			return fmt.Errorf("MCP recipient chain is incomplete")
		}
	}
	if !verifyCoverage {
		return ctx.Err()
	}
	var unknown bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions e LEFT JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=e.id AND c.session_id=e.session_id LEFT JOIN guarded_toolfree_children_v1 f ON f.execution_id=e.id AND f.session_id=e.session_id AND f.parent_id=e.parent_id AND f.agent=e.agent AND e.delegation=e.agent AND f.kind='intent-analysis' WHERE e.session_id=? AND e.id!=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id) AND c.execution_id IS NULL AND NOT (f.execution_id IS NOT NULL AND e.parent_id=? AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!='')))) AND NOT (e.parent_id=? AND e.delegation='synthesis-retry' AND EXISTS(SELECT 1 FROM synthesis_attempts a WHERE a.execution_id=e.id) AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!='')))))`, root.SessionID, root.ExecutionID, root.ExecutionID, root.ExecutionID).Scan(&unknown)
	if err != nil {
		return err
	}
	if unknown {
		return fmt.Errorf("MCP child history lacks guarded coverage")
	}
	err = conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages m JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=m.execution_id AND c.session_id=m.session_id LEFT JOIN guarded_child_mcp_history_v1 h ON h.message_id=m.id WHERE m.session_id=? AND m.seq<? AND m.role='tool' AND m.tool_name LIKE 'mcp\_%' ESCAPE '\'`+nonSourceMCPCondition+` AND h.message_id IS NULL AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id))`, append([]any{root.SessionID, start}, nonSourceMCPResults()...)...).Scan(&unknown)
	if err != nil {
		return err
	}
	if unknown {
		return fmt.Errorf("MCP child result lacks source provenance")
	}
	return ctx.Err()
}
