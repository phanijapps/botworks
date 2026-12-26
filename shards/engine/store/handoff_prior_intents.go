package store

import (
	"context"
	"fmt"
)

type boundedHandoffIntent struct {
	ToolIntentReceipt
	end int64
}

// handoffPriorIntents rechecks each earlier attempt's complete host audit.
// Source identity and current authorization are checked separately under the
// final admission lease. Legacy/unbound activity cannot establish coverage.
func handoffPriorIntents(ctx context.Context, db intentQueryer, sessionID, rootID, attemptID string, start int64) ([]boundedHandoffIntent, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,execution_id,COALESCE(end_seq,0) FROM goal_attempts WHERE session_id=? AND id!=? AND start_seq<? ORDER BY start_seq LIMIT 129`, sessionID, attemptID, start)
	if err != nil {
		return nil, err
	}
	type priorAttempt struct {
		id  string
		end int64
	}
	var attempts []priorAttempt
	for rows.Next() {
		var id, root string
		var end int64
		if err = rows.Scan(&id, &root, &end); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if id == "" || root != rootID || end <= 0 || end >= start || len(attempts) >= 128 {
			_ = rows.Close()
			return nil, fmt.Errorf("prior handoff attempt is unavailable or overlaps")
		}
		attempts = append(attempts, priorAttempt{id: id, end: end})
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	var unbound bool
	if err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages m WHERE m.session_id=? AND m.seq<? AND m.role='assistant' AND COALESCE(m.tool_calls,'') NOT IN ('','[]') AND NOT EXISTS(SELECT 1 FROM tool_intent_receipts_v1 r WHERE r.message_id=m.id AND r.session_id=m.session_id AND r.execution_id=m.execution_id AND r.seq=m.seq AND r.calls=m.tool_calls))`, sessionID, start).Scan(&unbound); err != nil || unbound {
		return nil, fmt.Errorf("prior tool intent is unbound")
	}
	var result []boundedHandoffIntent
	var total int64
	for _, attempt := range attempts {
		receipts, end, err := readToolIntents(ctx, db, sessionID, attempt.id, 32*1024*1024-total)
		if err != nil {
			return nil, fmt.Errorf("prior tool intent audit is unavailable: %w", err)
		}
		if end != attempt.end {
			return nil, fmt.Errorf("prior attempt boundary changed")
		}
		for _, receipt := range receipts {
			total += int64(len(receipt.Calls))
			if len(result) >= 1024 || total > 32*1024*1024 {
				return nil, fmt.Errorf("prior tool intent audit exceeds safety limits")
			}
			result = append(result, boundedHandoffIntent{ToolIntentReceipt: receipt, end: attempt.end})
		}
	}
	return result, nil
}
