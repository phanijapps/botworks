package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"zbot/zh/domain"
)

// validateChildNativeFetchAdmission rechecks each exact source and guarded
// ancestry under the source lease. It does not authorize recipients or tools.
func validateChildNativeFetchAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []ChildNativeFetchHistoryReference, verifyCoverage bool) error {
	return validateChildNativeFetchAdmissionAt(ctx, conn, root, attemptID, refs, verifyCoverage, time.Now())
}

func validateChildNativeFetchAdmissionAt(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []ChildNativeFetchHistoryReference, verifyCoverage bool, now time.Time) error {
	if len(refs) == 0 && !verifyCoverage {
		return nil
	}
	if len(refs) > 128 || attemptID == "" {
		return fmt.Errorf("child native fetch history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("child native fetch history has no current attempt")
	}
	var overlaps int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlaps); err != nil || overlaps != 0 {
		return fmt.Errorf("child native fetch history has overlapping or newer attempts")
	}
	var total int64
	for _, item := range refs {
		r := item.Reference
		total += r.Bytes
		if item.RootExecutionID != root.ExecutionID || r.SessionID != root.SessionID || r.ExecutionID == "" || r.ExecutionID == root.ExecutionID || r.MessageID == "" || r.Agent == "" || !r.SourceNamed || r.AttemptID == "" || r.Seq <= 0 || r.RowID <= 0 || r.Bytes < 0 || r.Bytes > 32*1024*1024 || total > 32*1024*1024 || len(r.ArgsDigest) != 64 || len(r.ViewDigest) != 64 || r.FetchedAt == "" || len(item.Origins) == 0 || len(item.Origins) > 15 || (r.AttemptID != attemptID && r.Seq >= start) || (r.AttemptID == attemptID && r.Seq <= start) {
			return fmt.Errorf("child native fetch history has an invalid boundary")
		}
		if err := validateChildNativeFetchReference(ctx, conn, item); err != nil {
			return err
		}
		if r.AttemptID != attemptID && !nativeFetchHistoricalAllowed(r, now) {
			return fmt.Errorf("earlier child native source has invalid time or does not permit reuse")
		}
	}
	if verifyCoverage {
		return validateChildNativeCoverage(ctx, conn, root, start, refs)
	}
	return ctx.Err()
}

// validateChildNativeCoverage checks the active child population and all
// prior child fetches under the lease. Current-attempt sources still require
// live tracking, and callers must separately authorize every recipient.
func validateChildNativeCoverage(ctx context.Context, conn *sql.Conn, root domain.Actor, start int64, refs []ChildNativeFetchHistoryReference) error {
	var unknown bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions e WHERE e.session_id=? AND e.id!=? AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=e.session_id AND r.execution_id=e.id) AND NOT EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 n JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=n.execution_id AND c.session_id=n.session_id AND c.root_execution_id=n.root_execution_id AND c.parent_id=n.parent_id AND c.agent=n.agent AND c.attempt_id=n.attempt_id JOIN goal_attempts a ON a.id=n.attempt_id AND a.session_id=n.session_id AND a.execution_id=n.root_execution_id WHERE n.execution_id=e.id AND n.session_id=e.session_id AND n.root_execution_id=? AND n.parent_id=e.parent_id AND n.agent=e.agent AND e.delegation=e.agent) AND NOT EXISTS(SELECT 1 FROM guarded_toolfree_children_v1 f WHERE f.execution_id=e.id AND f.session_id=e.session_id AND f.parent_id=e.parent_id AND f.agent=e.agent AND e.delegation=e.agent AND f.kind='intent-analysis' AND e.parent_id=? AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!='')))) AND NOT (e.parent_id=? AND e.delegation='synthesis-retry' AND EXISTS(SELECT 1 FROM synthesis_attempts s WHERE s.execution_id=e.id) AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=e.session_id AND m.execution_id=e.id AND (m.role='tool' OR (m.role='assistant' AND COALESCE(m.tool_calls,'')!='')))))`, root.SessionID, root.ExecutionID, root.ExecutionID, root.ExecutionID, root.ExecutionID).Scan(&unknown)
	if err != nil {
		return err
	}
	if unknown {
		return fmt.Errorf("child native history lacks guarded coverage")
	}
	byID := make(map[string]int64, len(refs))
	for _, item := range refs {
		byID[item.Reference.MessageID] = item.Reference.Seq
	}
	rows, err := conn.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END,m.seq,COALESCE(m.content,'') FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id WHERE m.session_id=? AND m.execution_id!=? AND m.seq<? AND m.role='tool' AND m.tool_name='karta_fetch_url' AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id) ORDER BY m.seq LIMIT 129`, root.SessionID, root.ExecutionID, start)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count := 0
	var unresolved []struct {
		id  string
		seq int64
	}
	for rows.Next() {
		var id, content string
		var seq int64
		if err = rows.Scan(&id, &seq, &content); err != nil {
			return err
		}
		count++
		if count > 128 || id == "" || seq <= 0 {
			return fmt.Errorf("earlier child native history lacks a source receipt")
		}
		// A failed fetch carries no server content and gets no receipt; it is
		// not a gap (see nonSourceNativeFetch).
		if nonSourceNativeFetch(content) {
			continue
		}
		if byID[id] != seq {
			unresolved = append(unresolved, struct {
				id  string
				seq int64
			}{id, seq})
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	_ = rows.Close()
	for _, item := range unresolved {
		valid, err := validNativeFetchRefusal(ctx, conn, root.SessionID, root.ExecutionID, item.id, item.seq)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("earlier child native history lacks a source receipt")
		}
	}
	return ctx.Err()
}
