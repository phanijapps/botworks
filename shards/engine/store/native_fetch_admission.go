package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"zbot/zh/domain"
)

// validateNativeFetchAdmission is called while the source write lease is held.
// It checks identity and exact content, not current registry or recipient policy.
func validateNativeFetchAdmission(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []NativeFetchHistoryReference, verifyCoverage bool) error {
	return validateNativeFetchAdmissionAt(ctx, conn, root, attemptID, refs, verifyCoverage, time.Now())
}

func validateNativeFetchAdmissionAt(ctx context.Context, conn *sql.Conn, root domain.Actor, attemptID string, refs []NativeFetchHistoryReference, verifyCoverage bool, now time.Time) error {
	if len(refs) == 0 && !verifyCoverage {
		return nil
	}
	if len(refs) > 128 || attemptID == "" {
		return fmt.Errorf("native fetch history exceeds admission limits")
	}
	var start int64
	if err := conn.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running'`, attemptID, root.SessionID, root.ExecutionID).Scan(&start); err != nil {
		return fmt.Errorf("native fetch history has no current attempt")
	}
	var overlaps int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM goal_attempts WHERE session_id=? AND ((status='running' AND id!=?) OR start_seq>?)`, root.SessionID, attemptID, start).Scan(&overlaps); err != nil || overlaps != 0 {
		return fmt.Errorf("native fetch history has overlapping or newer attempts")
	}
	var total int64
	for _, ref := range refs {
		total += ref.Bytes
		if ref.SessionID != root.SessionID || ref.ExecutionID != root.ExecutionID || ref.MessageID == "" || ref.Agent == "" || (!ref.SourceNamed && ref.Agent != "root") || ref.AttemptID == "" || ref.Seq <= 0 || ref.RowID <= 0 || ref.Bytes < 0 || ref.Bytes > 32*1024*1024 || total > 32*1024*1024 || len(ref.ArgsDigest) != 64 || len(ref.ViewDigest) != 64 || ref.FetchedAt == "" || (ref.AttemptID != attemptID && ref.Seq >= start) || (ref.AttemptID == attemptID && ref.Seq <= start) {
			return fmt.Errorf("native fetch history has an invalid boundary")
		}
		if err := validateNativeFetchReference(ctx, conn, ref); err != nil {
			return err
		}
		if ref.AttemptID != attemptID && !nativeFetchHistoricalAllowed(ref, now) {
			return fmt.Errorf("earlier native source has invalid time or does not permit reuse")
		}
	}
	if verifyCoverage {
		return validateNativeFetchCoverage(ctx, conn, root, start, refs)
	}
	return ctx.Err()
}

// Recheck every prior root fetch under the lease, including failed and denied
// results, since derived assistant text could otherwise retain their contents.
// This does not establish coverage for delegated child sources.
func validateNativeFetchCoverage(ctx context.Context, conn *sql.Conn, root domain.Actor, start int64, refs []NativeFetchHistoryReference) error {
	byID := make(map[string]int64, len(refs))
	for _, ref := range refs {
		byID[ref.MessageID] = ref.Seq
	}
	rows, err := conn.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END,m.seq FROM messages m WHERE m.session_id=? AND m.execution_id=? AND m.seq<? AND m.role='tool' AND m.tool_name='karta_fetch_url' ORDER BY m.seq LIMIT 129`, root.SessionID, root.ExecutionID, start)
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
		var id string
		var seq int64
		if err = rows.Scan(&id, &seq); err != nil {
			return err
		}
		count++
		if count > 128 || id == "" || seq <= 0 {
			return fmt.Errorf("earlier native fetch history lacks a source receipt")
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
			return fmt.Errorf("earlier native fetch history lacks a source receipt")
		}
	}
	return ctx.Err()
}

// nativeFetchHistoricalAllowed sanity-checks a prior-attempt source's recorded
// time for history admission. Reuse eligibility (response directives) is a
// freshness concern for review and retry (FreshSource), not for showing a
// session its own recorded history.
func nativeFetchHistoricalAllowed(ref NativeFetchHistoryReference, now time.Time) bool {
	fetched, err := time.Parse(time.RFC3339Nano, ref.FetchedAt)
	return err == nil && !fetched.IsZero() && !fetched.After(now)
}
