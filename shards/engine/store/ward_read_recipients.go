package store

import (
	"context"
	"database/sql"
	"fmt"

	"zbot/zh/domain"
)

// validateWardReadRecipientCoverage checks the conservative set of children
// from the same or later historical attempts under the source lease. Their
// identities and chains are separately validated by the recipient admission.
func validateWardReadRecipientCoverage(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []WardReadHistoryReference, recipients []ChildMCPRecipient, verify, alreadyVerified bool) error {
	if !verify {
		return nil
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("ward read recipient history has no current attempt")
	}
	historical := false
	for _, ref := range refs {
		if !ref.Failed && ref.Seq < start {
			historical = true
			break
		}
	}
	if !historical {
		return nil
	}
	if !alreadyVerified {
		if err := validateChildMCPRecipientAdmission(ctx, conn, root, attemptID, recipients, true); err != nil {
			return err
		}
	}
	var invalid bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions e JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=e.id AND c.session_id=e.session_id WHERE e.session_id=? AND e.id!=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id) AND (c.root_execution_id!=? OR c.parent_id!=COALESCE(e.parent_id,'') OR c.agent!=e.agent OR e.delegation!=e.agent OR NOT EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=c.attempt_id AND a.session_id=c.session_id AND a.execution_id=c.root_execution_id)))`, root.SessionID, root.ExecutionID, root.ExecutionID).Scan(&invalid)
	if err != nil || invalid {
		return fmt.Errorf("ward read recipient audit is unavailable or changed")
	}
	known := make(map[string]ChildMCPRecipient, len(recipients))
	for _, item := range recipients {
		if len(item.Origins) == 0 {
			return fmt.Errorf("ward read recipient chain is invalid")
		}
		leaf := item.Origins[0].ExecutionID
		if old, exists := known[leaf]; exists && (old.AttemptID != item.AttemptID || old.AttemptStart != item.AttemptStart) {
			return fmt.Errorf("ward read recipient identity conflicts")
		}
		known[leaf] = item
	}
	rows, err := conn.QueryContext(ctx, `SELECT CASE WHEN length(CAST(e.id AS BLOB))<=512 THEN e.id ELSE '' END,CASE WHEN length(CAST(c.attempt_id AS BLOB))<=512 THEN c.attempt_id ELSE '' END,a.start_seq FROM executions e JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=e.id AND c.session_id=e.session_id AND c.root_execution_id=? AND c.parent_id=e.parent_id AND c.agent=e.agent AND e.delegation=e.agent JOIN goal_attempts a ON a.id=c.attempt_id AND a.session_id=c.session_id AND a.execution_id=c.root_execution_id WHERE e.session_id=? AND a.start_seq<? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id) LIMIT 10001`, root.ExecutionID, root.SessionID, start)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count, relevant := 0, 0
	for rows.Next() {
		var id, sourceAttempt string
		var sourceStart int64
		if err = rows.Scan(&id, &sourceAttempt, &sourceStart); err != nil {
			return err
		}
		count++
		if count > 10000 || id == "" || sourceAttempt == "" || sourceStart <= 0 {
			return fmt.Errorf("ward read recipient history exceeds safety limits")
		}
		needed := false
		for _, ref := range refs {
			if !ref.Failed && ref.Seq < start && (ref.AttemptID == sourceAttempt || ref.Seq < sourceStart) {
				needed = true
				break
			}
		}
		if !needed {
			continue
		}
		relevant++
		recipient, ok := known[id]
		if relevant > 128 || !ok || recipient.AttemptID != sourceAttempt || recipient.AttemptStart != sourceStart {
			return fmt.Errorf("ward read recipient history is incomplete")
		}
	}
	return rows.Err()
}
