package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"zbot/zh/domain"
)

// sessionStateSQL is applied with the main schema (fresh) and idempotently on
// existing databases (CREATE TABLE IF NOT EXISTS), bumping SchemaVersion to 2.
const sessionStateSQL = `
CREATE TABLE IF NOT EXISTS posts (
    id            TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    author        TEXT NOT NULL,
    feed          TEXT NOT NULL,
    body          TEXT NOT NULL,
    repost_of     TEXT,
    pinned        INTEGER NOT NULL DEFAULT 0,
    closed_by     TEXT,
    closed_at     TEXT,
    created_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_posts_feed   ON posts(session_id, feed, created_at);
CREATE TABLE IF NOT EXISTS follows (
    session_id            TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    follower_execution_id TEXT NOT NULL,
    feed                  TEXT NOT NULL,
    granted_by            TEXT NOT NULL,
    created_at            TEXT NOT NULL,
    PRIMARY KEY (session_id, follower_execution_id, feed)
);
CREATE INDEX IF NOT EXISTS idx_follows_reader ON follows(session_id, follower_execution_id);
`

// SessionState is the SQLite implementation of domain.SessionState. It is
// reached through the seam; nothing outside store touches its *sql.DB.
type SessionState struct {
	db *sql.DB
}

// SessionStateOf returns the store's session-state implementation.
func (s *Store) SessionStateOf() *SessionState { return &SessionState{db: s.db} }

// compile-time seam check.
// The read half satisfies the read methods; the writer (below) is the full seam.
var _ interface {
	ReadFeed(ctx context.Context, a domain.Actor, feed string, before string, limit int) (domain.FeedPage, error)
	DeleteSessionState(ctx context.Context, sessionID string) error
} = (*SessionState)(nil)

// actorFeed is the feed an actor owns and writes to.
func actorFeed(a domain.Actor) string {
	if a.Orchestrator || a.ExecutionID == "" {
		return domain.OrchestratorFeed
	}
	return a.ExecutionID
}

// mayRead reports whether the actor may read feed. The orchestrator follows
// every feed in the session: that is a capability of the role, not a row.
func mayRead(ctx context.Context, q queryer, a domain.Actor, feed string) (bool, error) {
	if a.Orchestrator || feed == domain.SharedFeed || feed == actorFeed(a) {
		return true, nil
	}
	if a.ExecutionID == "" {
		return false, nil
	}
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM follows WHERE session_id = ? AND follower_execution_id = ? AND feed = ?`,
		a.SessionID, a.ExecutionID, feed).Scan(&n)
	return n > 0, err
}

// queryer is the common subset of *sql.DB, *sql.Tx and *sql.Conn used here.
type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ReadFeed returns one bounded page newest first, pinned first. Visibility
// and page resolve in one query. A page is never delivered for a deleted
// session: the rows are gone, and callers hold the session admission lease.
func (s *SessionState) ReadFeed(ctx context.Context, a domain.Actor, feed string, before string, limit int) (domain.FeedPage, error) {
	ok, err := mayRead(ctx, s.db, a, feed)
	if err != nil {
		return domain.FeedPage{}, fmt.Errorf("store: read feed: %w", err)
	}
	if !ok {
		return domain.FeedPage{}, domain.ErrStateForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	// The cursor is the full sort key of the last post of the previous page,
	// scoped to THIS feed: (pinned, created_at, id) ordered DESC. A
	// session-wide timestamp cursor would skip or repeat posts across feeds
	// and mis-page around pinned items (review P2).
	older := ``
	args := []any{a.SessionID, feed}
	if before != "" {
		older = ` AND (p.pinned, p.created_at, p.id) < (SELECT q.pinned, q.created_at, q.id FROM posts q WHERE q.id = ? AND q.session_id = ? AND q.feed = ?)`
		args = append(args, before, a.SessionID, feed)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT p.id, p.author, p.feed, p.body, p.repost_of, p.pinned, p.closed_by, p.closed_at, p.created_at
FROM posts p
WHERE p.session_id = ? AND p.feed = ?`+older+`
ORDER BY p.pinned DESC, p.created_at DESC, p.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return domain.FeedPage{}, fmt.Errorf("store: read feed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var page domain.FeedPage
	for rows.Next() {
		var p domain.Post
		var body string
		var repost, closedBy, closedAt sql.NullString
		if err := rows.Scan(&p.ID, &p.Author, &p.Feed, &body, &repost, &p.Pinned, &closedBy, &closedAt, &p.CreatedAt); err != nil {
			return domain.FeedPage{}, fmt.Errorf("store: read feed: %w", err)
		}
		if err := json.Unmarshal([]byte(body), &p.Body); err != nil {
			return domain.FeedPage{}, fmt.Errorf("store: read feed: body: %w", err)
		}
		p.SessionID, p.RepostOf, p.ClosedBy, p.ClosedAt = a.SessionID, repost.String, closedBy.String, closedAt.String
		page.Posts = append(page.Posts, p)
	}
	if err := rows.Err(); err != nil {
		return domain.FeedPage{}, fmt.Errorf("store: read feed: %w", err)
	}
	if len(page.Posts) > limit {
		page.Posts = page.Posts[:limit]
		page.NextBefore = page.Posts[limit-1].ID
	}
	return page, nil
}

// DeleteSessionState removes the session's rows inside the caller's
// transaction (the session-delete path). Cascades make this a no-op when the
// session is already gone.
func (s *SessionState) DeleteSessionState(ctx context.Context, sessionID string) error {
	for _, stmt := range []string{`DELETE FROM follows WHERE session_id = ?`, `DELETE FROM posts WHERE session_id = ?`} {
		if _, err := s.db.ExecContext(ctx, stmt, sessionID); err != nil {
			return fmt.Errorf("store: delete session state: %w", err)
		}
	}
	return nil
}

// FeedList returns the distinct non-shared, non-orchestrator feeds (child
// execution IDs) that have posts in a session — the host's export set.
func (s *SessionState) FeedList(sessionID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT feed FROM posts WHERE session_id = ? AND feed NOT IN (?, ?) ORDER BY feed`,
		sessionID, domain.SharedFeed, domain.OrchestratorFeed)
	if err != nil {
		return nil, fmt.Errorf("store: feed list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, fmt.Errorf("store: feed list: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
