package store

import (
	"context"
	"database/sql"
	"fmt"

	"zbot/zh/domain"
)

// validateWardReadAdmission rechecks occurrences and complete source ancestry
// inside the source lease. The caller must separately authorize current ward,
// source and recipient tool/hook policy, and every transitive dependency.
func validateWardReadAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []WardReadHistoryReference, verifyCoverage bool, origins map[string]FeedOriginActor) error {
	if len(refs) == 0 && !verifyCoverage {
		return nil
	}
	if len(refs) > 128 || attemptID == "" {
		return fmt.Errorf("ward read history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("ward read history has no current attempt")
	}
	var overlaps int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlaps); err != nil || overlaps != 0 {
		return fmt.Errorf("ward read history has overlapping or newer attempts")
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if ref.SessionID != root.SessionID || ref.RootID != root.ExecutionID || ref.MessageID == "" || seen[ref.MessageID] || (ref.AttemptID != attemptID && ref.Seq >= start) || (ref.AttemptID == attemptID && ref.Seq <= start) {
			return fmt.Errorf("ward read history has an invalid boundary")
		}
		seen[ref.MessageID] = true
		actor, _, err := feedAdmissionOrigin(ctx, conn, root, ref.ExecutionID, origins)
		if err != nil || (ref.ExecutionID != ref.RootID && actor.Agent != ref.Agent) {
			return fmt.Errorf("ward read source ancestry cannot be reauthorized")
		}
		if err = validateWardReadAuditChain(ctx, conn, ref, origins); err != nil {
			return err
		}
		if err := validateWardReadHistory(ctx, conn, ref); err != nil {
			return err
		}
	}
	first, err := firstUnrecordedWardRead(ctx, conn, root.SessionID, root.ExecutionID, start, refs)
	if err != nil {
		return err
	}
	if first != 0 {
		return fmt.Errorf("earlier read result lacks authorization provenance")
	}
	return ctx.Err()
}

// A matching execution tree alone is insufficient: every source ancestor
// must still have the guarded audit for the source's original attempt.
func validateWardReadAuditChain(ctx context.Context, db queryer, ref WardReadHistoryReference, origins map[string]FeedOriginActor) error {
	current := ref.ExecutionID
	seen := make(map[string]bool)
	var chain []FeedOriginActor
	for current != ref.RootID {
		if current == "" || seen[current] || len(seen) >= 15 {
			return fmt.Errorf("ward read source audit chain is invalid")
		}
		seen[current] = true
		expected, ok := origins[current]
		if !ok || expected.ExecutionID != current || expected.ParentID == "" || expected.Agent == "" {
			return fmt.Errorf("ward read source audit chain is unavailable")
		}
		var parent, agent string
		err := db.QueryRowContext(ctx, `SELECT n.parent_id,n.agent FROM guarded_child_native_audits_v1 n JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=n.execution_id AND c.session_id=n.session_id AND c.root_execution_id=n.root_execution_id AND c.parent_id=n.parent_id AND c.agent=n.agent AND c.attempt_id=n.attempt_id JOIN executions e ON e.id=n.execution_id AND e.session_id=n.session_id AND e.parent_id=n.parent_id AND e.agent=n.agent AND e.delegation=n.agent WHERE n.execution_id=? AND n.session_id=? AND n.root_execution_id=? AND n.attempt_id=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=n.session_id AND r.execution_id=n.execution_id)`, current, ref.SessionID, ref.RootID, ref.AttemptID).Scan(&parent, &agent)
		if err != nil || parent != expected.ParentID || agent != expected.Agent {
			return fmt.Errorf("ward read source audit chain changed")
		}
		chain = append(chain, expected)
		current = parent
	}
	for i, actor := range chain {
		if actor.Depth != len(chain)-i || (i == 0 && actor.Agent != ref.Agent) {
			return fmt.Errorf("ward read source audit depth or agent changed")
		}
	}
	return nil
}
