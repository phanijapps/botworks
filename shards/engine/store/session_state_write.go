package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"zbot/zh/domain"
)

// Timeline event kinds for session state. Mutation events carry post IDs,
// feed and actor only — never a private feed's body (that is readable only
// through the feed's visibility rules).
// Timeline event kinds for session state are domain.EventPost* and
// domain.EventFollowGranted; mutation events carry post IDs, feed and
// actor only — never a private feed's body.

// The excerpt verifier is domain.ExcerptVerifier, supplied by the host.

// SessionStateWriter holds the write half plus the host's excerpt verifier.
type SessionStateWriter struct {
	*SessionState
	verify domain.ExcerptVerifier
	// last describes the event committed by the most recent write, so the
	// caller can stream the identical frame after commit (the row is already
	// durable; the bus is fire-and-forget).
	last *domain.TimelineEvent
}

// LastEvent implements domain.EventCommitter.
func (w *SessionStateWriter) LastEvent() (domain.TimelineEvent, bool) {
	if w.last == nil {
		return domain.TimelineEvent{}, false
	}
	return *w.last, true
}

// Writer returns the write surface with the host's verifier bound.
func (s *SessionState) Writer(v domain.ExcerptVerifier) *SessionStateWriter {
	return &SessionStateWriter{SessionState: s, verify: v}
}

// compile-time seam check: the writer is the full SessionState.
var _ domain.SessionState = (*SessionStateWriter)(nil)

// Post writes a structured post to the actor's own feed. Every excerpt is
// verified against the approved view it cites; an unverifiable one refuses
// the whole post with no event. Free-text claims carry no denied-byte
// guarantee — the design says so explicitly rather than pretending a scan
// can prove provenance of prose.
func (w *SessionStateWriter) Post(ctx context.Context, a domain.Actor, p domain.PostRequest) (domain.Post, error) {
	// Every cited reference must resolve to an approved view the actor may
	// read — bare refs too, not only excerpts — so a post can never mint a
	// pointer to denied or foreign material. An empty excerpt text is the
	// "does this ref resolve" probe.
	for _, ref := range p.Refs {
		if ref == "" {
			continue
		}
		if w.verify == nil {
			return domain.Post{}, domain.ErrStateBadExcerpt
		}
		ok, err := w.verify.VerifyExcerpt(ctx, a, ref, "")
		if err != nil {
			return domain.Post{}, fmt.Errorf("store: post: verify ref: %w", err)
		}
		if !ok {
			return domain.Post{}, domain.ErrStateBadExcerpt
		}
	}
	for _, ex := range p.Excerpts {
		if w.verify == nil || ex.Ref == "" {
			return domain.Post{}, domain.ErrStateBadExcerpt
		}
		ok, err := w.verify.VerifyExcerpt(ctx, a, ex.Ref, ex.Text)
		if err != nil {
			return domain.Post{}, fmt.Errorf("store: post: verify excerpt: %w", err)
		}
		if !ok {
			return domain.Post{}, domain.ErrStateBadExcerpt
		}
	}
	if a.SessionID == "" || p.Claim == "" {
		return domain.Post{}, fmt.Errorf("store: post: session and claim required")
	}
	body, err := json.Marshal(p)
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: post: body: %w", err)
	}
	post := domain.Post{ID: uuid.NewString(), SessionID: a.SessionID, Author: a.ExecutionID, Feed: actorFeed(a), Body: p, CreatedAt: now()}
	if a.Orchestrator || a.ExecutionID == "" {
		post.Author = domain.OrchestratorFeed
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: post: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve the first error; ErrTxDone after commit
	if _, err := tx.ExecContext(ctx, `INSERT INTO posts (id, session_id, author, feed, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		post.ID, post.SessionID, post.Author, post.Feed, string(body), post.CreatedAt); err != nil {
		return domain.Post{}, fmt.Errorf("store: post: insert: %w", err)
	}
	ev := stateEvent(a, domain.EventPostCreated, post, "")
	if err := appendEvent(tx, ev); err != nil {
		return domain.Post{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Post{}, fmt.Errorf("store: post: commit: %w", err)
	}
	w.last = committedFrame(ev, a, post)
	return post, nil
}

// Repost promotes a post into the shared feed. Only the source post's
// author or the orchestrator may repost; a follower cannot. The shared
// post and its event commit together: an event-insert failure after the
// shared insert rolls the post back and publishes nothing.
func (w *SessionStateWriter) Repost(ctx context.Context, a domain.Actor, sourcePostID, note string) (domain.Post, error) {
	return w.repost(ctx, a, sourcePostID, note, "")
}

// PrepareRepost returns the exact source body and candidate for inspection;
// the source remains private until CommitRepost checks it and publishes.
func (w *SessionStateWriter) PrepareRepost(ctx context.Context, a domain.Actor, sourceID, note string) (string, string, error) {
	var author, body string
	err := w.db.QueryRowContext(ctx, `SELECT author, body FROM posts WHERE id = ? AND session_id = ?`, sourceID, a.SessionID).Scan(&author, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", domain.ErrStateNotFound
	}
	if err != nil {
		return "", "", err
	}
	if !a.Orchestrator && a.ExecutionID != "" && author != actorFeed(a) {
		return "", "", domain.ErrStateForbidden
	}
	var candidate domain.PostRequest
	if err := json.Unmarshal([]byte(body), &candidate); err != nil {
		return "", "", err
	}
	if note != "" {
		candidate.Claim = note + "\n\n" + candidate.Claim
	}
	encoded, err := json.Marshal(candidate)
	if err != nil {
		return "", "", err
	}
	if len(encoded) > 4096 {
		return "", "", fmt.Errorf("store: repost: candidate exceeds hook inspection limit")
	}
	return body, string(encoded), nil
}

// CommitRepost publishes only if the source still equals the inspected body.
func (w *SessionStateWriter) CommitRepost(ctx context.Context, a domain.Actor, sourceID, note, expected string) (domain.Post, error) {
	if expected == "" {
		return domain.Post{}, fmt.Errorf("store: repost: missing inspected source")
	}
	return w.repost(ctx, a, sourceID, note, expected)
}

func (w *SessionStateWriter) repost(ctx context.Context, a domain.Actor, sourcePostID, note, expected string) (domain.Post, error) {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: repost: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve the first error; ErrTxDone after commit
	var srcAuthor, srcFeed, srcBody string
	err = tx.QueryRowContext(ctx, `SELECT author, feed, body FROM posts WHERE id = ? AND session_id = ?`, sourcePostID, a.SessionID).
		Scan(&srcAuthor, &srcFeed, &srcBody)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Post{}, domain.ErrStateNotFound
	}
	if err != nil {
		return domain.Post{}, fmt.Errorf("store: repost: source: %w", err)
	}
	if !a.Orchestrator && a.ExecutionID != "" && srcAuthor != actorFeed(a) {
		return domain.Post{}, domain.ErrStateForbidden
	}
	if expected != "" && srcBody != expected {
		return domain.Post{}, fmt.Errorf("store: repost: source changed after inspection")
	}
	var body domain.PostRequest
	if err := json.Unmarshal([]byte(srcBody), &body); err != nil {
		return domain.Post{}, fmt.Errorf("store: repost: source body: %w", err)
	}
	if note != "" {
		body.Claim = note + "\n\n" + body.Claim
	}
	post := domain.Post{ID: uuid.NewString(), SessionID: a.SessionID, Author: actorFeed(a), Feed: domain.SharedFeed, Body: body, CreatedAt: now(), RepostOf: sourcePostID}
	raw, _ := json.Marshal(body)
	if _, err := tx.ExecContext(ctx, `INSERT INTO posts (id, session_id, author, feed, body, repost_of, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		post.ID, post.SessionID, post.Author, post.Feed, string(raw), post.RepostOf, post.CreatedAt); err != nil {
		return domain.Post{}, fmt.Errorf("store: repost: insert: %w", err)
	}
	ev := stateEvent(a, domain.EventPostReposted, post, sourcePostID)
	if err := appendEvent(tx, ev); err != nil {
		return domain.Post{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Post{}, fmt.Errorf("store: repost: commit: %w", err)
	}
	w.last = committedFrame(ev, a, post)
	return post, nil
}

// GrantFollow lets a feed's owner admit a follower. The owner is always the
// authenticated actor; the recipient must be an existing execution in the
// same session. A reader can never grant itself a follow because it cannot
// name the owner — the host derives the owner from the caller.
func (w *SessionStateWriter) GrantFollow(ctx context.Context, owner domain.Actor, followerExecID string) error {
	feed := actorFeed(owner)
	// A non-orchestrator actor owns exactly one feed: its own. A caller can
	// never grant on another agent's feed because the owner is the caller.
	if followerExecID == "" || followerExecID == owner.ExecutionID {
		return domain.ErrStateNotSameSession
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: follow: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve the first error; ErrTxDone after commit
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM executions WHERE id = ? AND session_id = ? AND id <> ?`, followerExecID, owner.SessionID, owner.ExecutionID).Scan(&n); err != nil {
		return fmt.Errorf("store: follow: recipient: %w", err)
	}
	if n == 0 {
		return domain.ErrStateNotSameSession
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO follows (session_id, follower_execution_id, feed, granted_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		owner.SessionID, followerExecID, feed, owner.ExecutionID, now()); err != nil {
		return fmt.Errorf("store: follow: insert: %w", err)
	}
	ev := stateEvent(owner, domain.EventFollowGranted, domain.Post{ID: followerExecID, Feed: feed}, "")
	if err := appendEvent(tx, ev); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	w.last = committedFrame(ev, owner, domain.Post{ID: followerExecID, Feed: feed})
	return nil
}

// Pin and Close curate the shared feed. Orchestrator only; the post body
// and author are never altered.
func (w *SessionStateWriter) Pin(ctx context.Context, a domain.Actor, postID string) error {
	return w.curate(ctx, a, postID, `UPDATE posts SET pinned = 1 WHERE id = ? AND session_id = ? AND feed = ?`, domain.EventPostPinned, "")
}

// Close marks a shared post closed, recording the superseding post when one
// exists. Orchestrator only; the post's body and author are untouched.
func (w *SessionStateWriter) Close(ctx context.Context, a domain.Actor, postID, supersededBy string) error {
	return w.curate(ctx, a, postID, `UPDATE posts SET closed_by = ?, closed_at = ? WHERE id = ? AND session_id = ? AND feed = ?`, domain.EventPostClosed, supersededBy)
}

func (w *SessionStateWriter) curate(ctx context.Context, actor domain.Actor, postID, stmt string, kind domain.TimelineEventKind, supersededBy string) error {
	if !actor.Orchestrator && actor.ExecutionID != "" {
		return domain.ErrStateForbidden
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: curate: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve the first error; ErrTxDone after commit
	args := []any{postID, actor.SessionID, domain.SharedFeed}
	if kind == domain.EventPostClosed {
		args = []any{actorFeed(actor), now(), postID, actor.SessionID, domain.SharedFeed}
	}
	res, err := tx.ExecContext(ctx, stmt, args...)
	if err != nil {
		return fmt.Errorf("store: curate: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: curate: rows affected: %w", err)
	}
	if n == 0 {
		return domain.ErrStateNotFound
	}
	ev := stateEvent(actor, kind, domain.Post{ID: postID, Feed: domain.SharedFeed}, supersededBy)
	if err := appendEvent(tx, ev); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	w.last = committedFrame(ev, actor, domain.Post{ID: postID, Feed: domain.SharedFeed})
	return nil
}

// stateEvent builds the attributed, metadata-only event for a mutation. It
// never includes a body: post ID, feed, actor and (for reposts/closes) the
// cited post are the whole payload.
func stateEvent(a domain.Actor, kind domain.TimelineEventKind, p domain.Post, ref string) Event {
	payload, _ := json.Marshal(domain.TimelineEvent{SessionState: &domain.SessionStatePayload{
		PostID: p.ID, Feed: p.Feed, Actor: actorName(a), Ref: ref}})
	return Event{ID: uuid.NewString(), SessionID: a.SessionID, ExecutionID: a.ExecutionID, Agent: a.Agent,
		Kind: string(kind), Payload: string(payload), CreatedAt: now()}
}

func actorName(a domain.Actor) string {
	if a.Orchestrator || a.ExecutionID == "" {
		return domain.OrchestratorFeed
	}
	return a.ExecutionID
}

// committedFrame is the live frame for a committed event: the same ID,
// attribution, kind, payload and timestamp the durable row carries.
func committedFrame(ev Event, a domain.Actor, p domain.Post) *domain.TimelineEvent {
	var te domain.TimelineEvent
	_ = json.Unmarshal([]byte(ev.Payload), &te)
	ts, _ := time.Parse(time.RFC3339Nano, ev.CreatedAt)
	te.ID, te.SessionID, te.ParentID, te.Agent, te.ExecutionID = ev.ID, ev.SessionID, ev.ParentID, a.Agent, ev.ExecutionID
	te.Kind = domain.TimelineEventKind(ev.Kind)
	te.Timestamp = ts
	return &te
}
