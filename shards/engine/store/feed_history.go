package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"zbot/zh/domain"
)

const feedHistorySQL = `CREATE TABLE IF NOT EXISTS feed_history_views (
 message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 feed TEXT NOT NULL,
 view TEXT NOT NULL
);`

const maxFeedHistoryBytes = 1024 * 1024

// SaveFeedHistory records a post-hook-approved feed page separately from
// owned excerpt projections. It cannot grant get_message_by_id access.
func (s *Store) SaveFeedHistory(ctx context.Context, actor domain.Actor, messageID, feed, view string) error {
	_, err := s.SaveFeedHistoryReference(ctx, actor, messageID, feed, view)
	return err
}

// SaveFeedHistoryReference returns the committed page identity for live reuse.
func (s *Store) SaveFeedHistoryReference(ctx context.Context, actor domain.Actor, messageID, feed, view string) (FeedHistoryReference, error) {
	if actor.SessionID == "" || actor.ExecutionID == "" || messageID == "" || feed == "" || len(view) > maxFeedHistoryBytes {
		return FeedHistoryReference{}, fmt.Errorf("store: invalid feed history")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FeedHistoryReference{}, fmt.Errorf("store: begin feed history: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup
	if err = validateFeedHistory(ctx, tx, actor, feed, view); err != nil {
		return FeedHistoryReference{}, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO feed_history_views(message_id,session_id,execution_id,feed,view)
 SELECT id,session_id,execution_id,?,? FROM messages WHERE id=? AND session_id=? AND execution_id=? AND role='tool' AND tool_name='karta_read_feed'`, feed, view, messageID, actor.SessionID, actor.ExecutionID)
	if err != nil {
		return FeedHistoryReference{}, fmt.Errorf("store: save feed history: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return FeedHistoryReference{}, err
	}
	if n != 1 {
		return FeedHistoryReference{}, fmt.Errorf("store: feed history has no matching tool occurrence")
	}
	rowID, err := result.LastInsertId()
	if err != nil || rowID <= 0 {
		return FeedHistoryReference{}, fmt.Errorf("store: feed history identity unavailable")
	}
	digest := sha256.Sum256([]byte(view))
	if !actor.Orchestrator {
		result, err := tx.ExecContext(ctx, `INSERT INTO guarded_child_feed_occurrences(message_id,execution_id,session_id,page_rowid,page_bytes,page_digest)
 SELECT ?,execution_id,session_id,?,?,? FROM guarded_child_feed_audits WHERE execution_id=? AND session_id=? AND agent=? AND version=2`, messageID, rowID, len(view), hex.EncodeToString(digest[:]), actor.ExecutionID, actor.SessionID, actor.Agent)
		if err != nil {
			return FeedHistoryReference{}, fmt.Errorf("store: save child feed occurrence: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return FeedHistoryReference{}, err
		}
		if n != 1 {
			return FeedHistoryReference{}, fmt.Errorf("store: child feed audit unavailable")
		}
	}
	if err = tx.Commit(); err != nil {
		return FeedHistoryReference{}, err
	}
	return FeedHistoryReference{MessageID: messageID, SessionID: actor.SessionID, ExecutionID: actor.ExecutionID, RowID: rowID, Bytes: int64(len(view)), Digest: hex.EncodeToString(digest[:])}, nil
}

// ReadFeedHistory returns a prior approved page only while its actor can still
// read the feed and every recorded post still matches in the same snapshot.
func (s *Store) ReadFeedHistory(ctx context.Context, actor domain.Actor, messageID string) (string, bool, error) {
	return s.readFeedHistory(ctx, actor, messageID, 0, 0, "")
}

// ReadFeedHistoryVersioned refuses a projection that differs from the
// occurrence and byte count observed during the bounded history snapshot.
func (s *Store) ReadFeedHistoryVersioned(ctx context.Context, actor domain.Actor, messageID string, rowID, size int64, digest string) (string, bool, error) {
	if rowID <= 0 || size < 0 || len(digest) != sha256.Size*2 {
		return "", false, fmt.Errorf("store: feed history was not approved in the history snapshot")
	}
	return s.readFeedHistory(ctx, actor, messageID, rowID, size, digest)
}

func (s *Store) readFeedHistory(ctx context.Context, actor domain.Actor, messageID string, expectedRowID, expectedBytes int64, expectedDigest string) (string, bool, error) {
	if actor.SessionID == "" || actor.ExecutionID == "" || messageID == "" {
		return "", false, fmt.Errorf("store: invalid feed history actor")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup
	var feed, view string
	var rowID, viewBytes int64
	err = tx.QueryRowContext(ctx, `SELECT feed,CASE WHEN length(CAST(view AS BLOB)) <= ? AND (?=0 OR (rowid=? AND length(CAST(view AS BLOB))=?)) THEN view ELSE '' END,length(CAST(view AS BLOB)),rowid FROM feed_history_views WHERE message_id=? AND session_id=? AND execution_id=?`, maxFeedHistoryBytes, expectedRowID, expectedRowID, expectedBytes, messageID, actor.SessionID, actor.ExecutionID).Scan(&feed, &view, &viewBytes, &rowID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: read feed history: %w", err)
	}
	if expectedRowID != 0 && (rowID != expectedRowID || viewBytes != expectedBytes) {
		return "", false, fmt.Errorf("store: feed history changed after the history snapshot")
	}
	if viewBytes > maxFeedHistoryBytes {
		return "", false, fmt.Errorf("store: feed history exceeds safety limit")
	}
	if expectedRowID != 0 {
		digest := sha256.Sum256([]byte(view))
		if hex.EncodeToString(digest[:]) != expectedDigest {
			return "", false, fmt.Errorf("store: feed history changed after the history snapshot")
		}
	}
	if err = validateFeedHistory(ctx, tx, actor, feed, view); err != nil {
		return "", false, err
	}
	if err = tx.Commit(); err != nil {
		return "", false, err
	}
	return view, true, nil
}

// validateFeedHistory only accepts exact recorded posts from the same feed
// and session; a changed/revoked/deleted post makes the entire page unusable.
func validateFeedHistory(ctx context.Context, tx queryer, actor domain.Actor, feed, view string) error {
	var isRoot bool
	if err := tx.QueryRowContext(ctx, `SELECT parent_id IS NULL AND delegation='root' FROM executions WHERE id=? AND session_id=?`, actor.ExecutionID, actor.SessionID).Scan(&isRoot); err != nil {
		return domain.ErrStateForbidden
	}
	if actor.Orchestrator && !isRoot {
		return domain.ErrStateForbidden
	}
	allowed, err := mayRead(ctx, tx, actor, feed)
	if err != nil {
		return fmt.Errorf("store: check feed history access: %w", err)
	}
	if !allowed {
		return domain.ErrStateForbidden
	}
	if !strings.HasPrefix(strings.TrimSpace(view), "{") {
		return fmt.Errorf("store: invalid feed history page")
	}
	var page domain.FeedPage
	if err = json.Unmarshal([]byte(view), &page); err != nil || len(page.Posts) > 100 {
		return fmt.Errorf("store: invalid feed history page")
	}
	canonical, err := json.Marshal(page)
	if err != nil || string(canonical) != view {
		return fmt.Errorf("store: non-canonical feed history page")
	}
	if page.NextBefore != "" && (len(page.Posts) == 0 || page.NextBefore != page.Posts[len(page.Posts)-1].ID) {
		return fmt.Errorf("store: invalid feed history cursor")
	}
	seen := map[string]bool{}
	for _, saved := range page.Posts {
		if saved.ID == "" || seen[saved.ID] || saved.SessionID != actor.SessionID || saved.Feed != feed {
			return fmt.Errorf("store: invalid feed history post")
		}
		seen[saved.ID] = true
		var current domain.Post
		var body sql.NullString
		var repost, closedBy, closedAt sql.NullString
		err = tx.QueryRowContext(ctx, `SELECT id,author,feed,CASE WHEN length(CAST(body AS BLOB))<=? THEN body ELSE NULL END,repost_of,pinned,closed_by,closed_at,created_at FROM posts WHERE id=? AND session_id=? AND feed=?`, maxFeedHistoryBytes, saved.ID, actor.SessionID, feed).Scan(&current.ID, &current.Author, &current.Feed, &body, &repost, &current.Pinned, &closedBy, &closedAt, &current.CreatedAt)
		if err != nil {
			return fmt.Errorf("store: feed history post no longer available")
		}
		if !body.Valid {
			return fmt.Errorf("store: feed history post exceeds safety limit")
		}
		if err = json.Unmarshal([]byte(body.String), &current.Body); err != nil {
			return fmt.Errorf("store: invalid saved feed post")
		}
		current.SessionID = actor.SessionID
		current.RepostOf = repost.String
		current.ClosedBy = closedBy.String
		current.ClosedAt = closedAt.String
		if !reflect.DeepEqual(current, saved) {
			return fmt.Errorf("store: feed history changed since approval")
		}
	}
	return nil
}
