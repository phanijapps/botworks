package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// ErrIncompleteGoalEvidence means the host cannot form an exhaustive,
// approved evidence packet for an active goal attempt.
var ErrIncompleteGoalEvidence = errors.New("goal evidence: incomplete or unauthorized")

// CompleteGoalEvidence returns every approved, bounded candidate source in
// this active root turn. It fails closed on omitted, blocked, oversized or
// unclassified tool results. The caller must still reauthorize the returned
// sources against current policy and serialize this snapshot with any stop.
func (s *Store) CompleteGoalEvidence(ctx context.Context, sessionID, executionID, attemptID string) ([]SynthesisEvidence, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	if err = validateReviewInstructions(ctx, tx, sessionID, executionID, attemptID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(m.id AS BLOB))<=512 THEN m.id ELSE '' END, CASE WHEN length(CAST(COALESCE(m.tool_name,'') AS BLOB))<=256 THEN COALESCE(m.tool_name,'') ELSE '' END, CASE WHEN length(CAST(v.view AS BLOB))<=8192 THEN v.view END, v.readable, r.fetched_at, r.reusable FROM goal_attempts a JOIN messages m ON m.session_id = a.session_id AND m.execution_id = a.execution_id AND m.seq > a.start_seq LEFT JOIN delegation_result_views v ON v.message_id = m.id LEFT JOIN source_reuse_metadata r ON r.message_id = m.id WHERE a.id = ? AND a.session_id = ? AND a.execution_id = ? AND a.status = 'running' AND m.role = 'tool' ORDER BY m.seq LIMIT 129`, attemptID, sessionID, executionID)
	if err != nil {
		return nil, fmt.Errorf("store: complete goal evidence: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SynthesisEvidence
	examined, bytes := 0, 0
	for rows.Next() {
		examined++
		if examined > 128 {
			return nil, ErrIncompleteGoalEvidence
		}
		var item SynthesisEvidence
		var view sql.NullString
		var readable sql.NullInt64
		var fetched sql.NullString
		var reusable sql.NullInt64
		if err := rows.Scan(&item.ID, &item.Tool, &view, &readable, &fetched, &reusable); err != nil {
			return nil, err
		}
		if goalEvidenceControlTool(item.Tool) {
			continue
		}
		// The built-in fetch rejects oversized bodies instead of truncating;
		// other tools and delegation handoffs cannot currently prove that
		// their visible output contains all of their source material.
		if item.ID == "" || item.Tool != "karta_fetch_url" || !view.Valid || !utf8.ValidString(view.String) || !readable.Valid || readable.Int64 == 0 || !approvedSynthesisView(item.Tool, view.String, true) {
			return nil, ErrIncompleteGoalEvidence
		}
		if fetched.Valid && reusable.Valid {
			if parsed, err := time.Parse(time.RFC3339Nano, fetched.String); err == nil {
				item.FetchedAt, item.Reusable = parsed, reusable.Int64 != 0
			}
		}
		if !item.FreshSource(time.Now()) {
			return nil, ErrIncompleteGoalEvidence
		}
		item.Text = view.String
		bytes += len(item.Text)
		if len(out) >= 32 || len(item.Text) > 8192 || bytes > 32768 {
			return nil, ErrIncompleteGoalEvidence
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrIncompleteGoalEvidence
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	refs, err := nativeFetchSnapshotForAttempt(ctx, tx, sessionID, executionID, attemptID)
	if err != nil {
		return nil, fmt.Errorf("goal evidence: source provenance: %w", err)
	}
	byID := make(map[string]NativeFetchHistoryReference, len(refs))
	for _, ref := range refs {
		byID[ref.MessageID] = ref
	}
	for i := range out {
		ref, ok := byID[out[i].ID]
		if !ok || ref.AttemptID != attemptID {
			return nil, ErrIncompleteGoalEvidence
		}
		out[i].NativeRef = &ref
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func goalEvidenceControlTool(name string) bool {
	switch name {
	case "karta_plan_step", "karta_plan_update", "karta_evidence_list", "karta_assess_requirement", "karta_request_synthesis":
		return true
	default:
		return false
	}
}
