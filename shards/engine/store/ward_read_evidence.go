package store

import (
	"context"
	"fmt"
)

// WardReadEvidence is an exact post-hook view. Failed results contain only a
// fixed non-source message. Neither kind grants permission for model reuse.
type WardReadEvidence struct {
	MessageID string
	Text      string
	Failed    bool
}

// SnapshotWardReadEvidence reads complete known views without re-running file
// tools. The caller must still prove occurrence completeness and authorize the
// source, ward, hooks and recipients under the final model-admission lease.
func (s *Store) SnapshotWardReadEvidence(ctx context.Context, sessionID, rootID string, occurrences []WardReadOccurrence) ([]WardReadEvidence, error) {
	if sessionID == "" || rootID == "" || len(occurrences) > 128 {
		return nil, fmt.Errorf("ward read evidence has an invalid boundary")
	}
	seen := make(map[string]bool, len(occurrences))
	var total int64
	for _, item := range occurrences {
		r := item.Reference
		if r.SessionID != sessionID || r.RootID != rootID || r.MessageID == "" || seen[r.MessageID] || r.Bytes < 0 || r.Bytes > 32*1024*1024 || total > 32*1024*1024-r.Bytes || len(item.Origins) > 15 || (r.ExecutionID == rootID && len(item.Origins) != 0) {
			return nil, fmt.Errorf("ward read evidence exceeds limits or has an invalid occurrence")
		}
		seen[r.MessageID] = true
		total += r.Bytes
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	views := make([]WardReadEvidence, 0, len(occurrences))
	for _, item := range occurrences {
		r := item.Reference
		origins := make(map[string]FeedOriginActor, len(item.Origins))
		current := r.ExecutionID
		for i, actor := range item.Origins {
			if _, exists := origins[actor.ExecutionID]; exists || actor.ExecutionID == "" || actor.ExecutionID != current || actor.Depth != len(item.Origins)-i {
				return nil, fmt.Errorf("ward read evidence ancestry is invalid")
			}
			origins[actor.ExecutionID] = actor
			current = actor.ParentID
		}
		if current != rootID {
			return nil, fmt.Errorf("ward read evidence ancestry is incomplete")
		}
		if err := validateWardReadHistory(ctx, tx, r); err != nil {
			return nil, err
		}
		if err := validateWardReadAuditChain(ctx, tx, r, origins); err != nil {
			return nil, err
		}
		var view string
		if err := tx.QueryRowContext(ctx, `SELECT view FROM delegation_result_views WHERE message_id=? AND rowid=? AND readable=? AND length(CAST(view AS BLOB))=?`, r.MessageID, r.RowID, !r.Failed, r.Bytes).Scan(&view); err != nil {
			return nil, fmt.Errorf("ward read evidence view is unavailable")
		}
		views = append(views, WardReadEvidence{MessageID: r.MessageID, Text: view, Failed: r.Failed})
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return views, nil
}
