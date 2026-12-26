package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"zbot/zh/domain"
)

// FeedEvidence is a complete approved page, not permission for later reuse.
type FeedEvidence struct {
	MessageID string
	Text      string
}

// SnapshotFeedEvidence checks the source and recipient chains and returns
// approved pages in one read snapshot. The caller must reauthorize current
// policy and every dependency under the model-admission lease before use.
func (s *Store) SnapshotFeedEvidence(ctx context.Context, refs []FeedHistoryReference, readers []domain.Actor, origins []FeedOriginActor) ([]FeedEvidence, error) {
	if len(refs) > 128 || len(readers) == 0 || len(readers) > 16 || len(origins) > 128 {
		return nil, fmt.Errorf("feed evidence exceeds safety limits")
	}
	seen := make(map[string]bool, len(refs))
	var total int64
	for _, ref := range refs {
		if ref.MessageID == "" || seen[ref.MessageID] || ref.RowID <= 0 || ref.Bytes < 0 || ref.Bytes > maxFeedHistoryBytes || len(ref.Digest) != sha256.Size*2 || total > 32*1024*1024-ref.Bytes {
			return nil, fmt.Errorf("feed evidence lacks a bounded approved identity")
		}
		seen[ref.MessageID] = true
		total += ref.Bytes
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	root, err := feedAdmissionReaders(ctx, tx, readers)
	if err != nil {
		return nil, err
	}
	originMap := make(map[string]FeedOriginActor, len(origins))
	for _, actor := range origins {
		if old, exists := originMap[actor.ExecutionID]; actor.ExecutionID == "" || (exists && old != actor) {
			return nil, fmt.Errorf("feed evidence has an invalid source chain")
		}
		originMap[actor.ExecutionID] = actor
	}
	result, err := collectFeedEvidence(ctx, tx, root, readers, refs, originMap)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

// collectFeedEvidence is shared by the read snapshot and the write lease so
// the exact same source, page and recipient checks apply to both boundaries.
func collectFeedEvidence(ctx context.Context, db queryer, root domain.Actor, readers []domain.Actor, refs []FeedHistoryReference, origins map[string]FeedOriginActor) ([]FeedEvidence, error) {
	var posts int
	result := make([]FeedEvidence, 0, len(refs))
	for _, ref := range refs {
		if ref.SessionID != root.SessionID {
			return nil, fmt.Errorf("feed history belongs to another session")
		}
		origin, chain, err := feedAdmissionOrigin(ctx, db, root, ref.ExecutionID, origins)
		if err != nil {
			return nil, err
		}
		var feed string
		var view sql.NullString
		err = db.QueryRowContext(ctx, `SELECT feed,CASE WHEN rowid=? AND length(CAST(view AS BLOB))=? THEN view ELSE NULL END FROM feed_history_views WHERE message_id=? AND session_id=? AND execution_id=?`, ref.RowID, ref.Bytes, ref.MessageID, ref.SessionID, ref.ExecutionID).Scan(&feed, &view)
		if err != nil || !view.Valid {
			return nil, fmt.Errorf("feed history changed or is no longer available")
		}
		digest := sha256.Sum256([]byte(view.String))
		if hex.EncodeToString(digest[:]) != ref.Digest {
			return nil, fmt.Errorf("feed history changed after it was loaded")
		}
		var page domain.FeedPage
		if err = json.Unmarshal([]byte(view.String), &page); err != nil {
			return nil, fmt.Errorf("feed history page is invalid")
		}
		posts += len(page.Posts)
		if posts > 2048 {
			return nil, fmt.Errorf("feed history exceeds safe admission post limits")
		}
		if err = validateFeedHistory(ctx, db, origin, feed, view.String); err != nil {
			return nil, fmt.Errorf("feed history cannot be reauthorized: %w", err)
		}
		for _, actor := range chain {
			allowed, err := mayRead(ctx, db, actor, feed)
			if err != nil {
				return nil, fmt.Errorf("feed history source chain check: %w", err)
			}
			if !allowed {
				return nil, fmt.Errorf("feed history source chain no longer has access")
			}
		}
		for _, actor := range readers[1:] {
			actor.Orchestrator = false
			allowed, err := mayRead(ctx, db, actor, feed)
			if err != nil {
				return nil, fmt.Errorf("feed history reader check: %w", err)
			}
			if !allowed {
				return nil, fmt.Errorf("feed history cannot be shared with the current delegated agent")
			}
		}
		result = append(result, FeedEvidence{MessageID: ref.MessageID, Text: view.String})
	}
	return result, ctx.Err()
}
