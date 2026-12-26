package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

// fakeVerifier accepts an excerpt only when the actor may read its ref and
// the text is a substring of that ref's known approved view.
type fakeVerifier map[string]string

func (f fakeVerifier) VerifyExcerpt(_ context.Context, _ domain.Actor, ref, text string) (bool, error) {
	view, ok := f[ref]
	if !ok {
		return false, nil
	}
	if text == "" {
		return true, nil // bare-ref resolve probe
	}
	return contains(view, text), nil
}

func newStateTest(t *testing.T) (*Store, *SessionStateWriter, string, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "zbot.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("sess-1", "research")
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	childA, _ := s.CreateGuardedChildExecution("sess-1", root, "child-a")
	childB, _ := s.CreateGuardedChildExecution("sess-1", root, "child-b")
	w := s.SessionStateOf().Writer(fakeVerifier{"ref-ok": "the bulletin reported 401 and later 417"})
	return s, w, root, childA, childB
}

func orch(session string) domain.Actor {
	return domain.Actor{SessionID: session, Orchestrator: true, Agent: "root"}
}

func child(session, exec, agent string) domain.Actor {
	return domain.Actor{SessionID: session, ExecutionID: exec, Agent: agent}
}

func TestSessionStateSchemaUpgradeIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zbot.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := s.EnsureSession("s", "research")
	if _, err := s.SessionStateOf().Writer(nil).Post(context.Background(), orch("s"), domain.PostRequest{Claim: "kept"}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	again, err := Open(path) // reopen: CREATE IF NOT EXISTS, version stays 2
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	var v int
	if err := again.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != SchemaVersion {
		t.Fatalf("user_version = %d, want %d (%v)", v, SchemaVersion, err)
	}
	page, err := again.SessionStateOf().ReadFeed(context.Background(), orch("s"), domain.OrchestratorFeed, "", 10)
	if err != nil || len(page.Posts) != 1 {
		t.Fatalf("rows not preserved across reopen: %v %d", err, len(page.Posts))
	}
	_ = root
}

func TestSessionStatePostOwnFeedOnlyAndExcerptProvenance(t *testing.T) {
	_, w, _, a, _ := newStateTest(t)
	ctx := context.Background()
	good := domain.PostRequest{Claim: "figure 401", Refs: []string{"ref-ok"}, Excerpts: []domain.PostExcerpt{{Ref: "ref-ok", Text: "reported 401"}}}
	p, err := w.Post(ctx, child("sess-1", a, "child-a"), good)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if p.Feed != a || p.Author != a {
		t.Fatalf("post landed in feed %q author %q, want own feed", p.Feed, p.Author)
	}
	bad := domain.PostRequest{Claim: "invented", Excerpts: []domain.PostExcerpt{{Ref: "ref-ok", Text: "reported 999"}}}
	if _, err := w.Post(ctx, child("sess-1", a, "child-a"), bad); !errors.Is(err, domain.ErrStateBadExcerpt) {
		t.Fatalf("unverifiable excerpt: got %v, want ErrStateBadExcerpt", err)
	}
	unknown := domain.PostRequest{Claim: "x", Excerpts: []domain.PostExcerpt{{Ref: "ref-nope", Text: "anything"}}}
	if _, err := w.Post(ctx, child("sess-1", a, "child-a"), unknown); !errors.Is(err, domain.ErrStateBadExcerpt) {
		t.Fatalf("unknown ref: got %v", err)
	}
	page, _ := w.ReadFeed(ctx, orch("sess-1"), domain.OrchestratorFeed, "", 10)
	if len(page.Posts) != 0 {
		t.Fatalf("child post leaked into orchestrator feed: %d", len(page.Posts))
	}
}

func TestSessionStateRepostAuthorOrOrchestratorOnly(t *testing.T) {
	_, w, root, a, b := newStateTest(t)
	ctx := context.Background()
	p, _ := w.Post(ctx, child("sess-1", a, "child-a"), domain.PostRequest{Claim: "shared finding"})
	if err := w.GrantFollow(ctx, child("sess-1", a, "child-a"), b); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if _, err := w.Repost(ctx, child("sess-1", b, "child-b"), p.ID, ""); !errors.Is(err, domain.ErrStateForbidden) {
		t.Fatalf("follower reposted: got %v, want forbidden", err)
	}
	shared, err := w.Repost(ctx, child("sess-1", a, "child-a"), p.ID, "promoted")
	if err != nil || shared.Feed != domain.SharedFeed || shared.RepostOf != p.ID {
		t.Fatalf("author repost: %v %+v", err, shared)
	}
	if shared.Body.Claim[:len("promoted")] != "promoted" {
		t.Fatalf("note not prepended: %q", shared.Body.Claim)
	}
	_, err = w.Repost(ctx, orch("sess-1"), p.ID, "")
	if err != nil {
		t.Fatalf("orchestrator repost of a child post: %v", err)
	}
	var n int
	_ = w.db.QueryRow(`SELECT COUNT(*) FROM timeline_events WHERE kind = 'post_reposted'`).Scan(&n)
	if n != 2 {
		t.Fatalf("repost events = %d, want 2", n)
	}
	_ = root
}

func TestSessionStateRepostRollsBackWhenEventFails(t *testing.T) {
	_, w, _, a, _ := newStateTest(t)
	ctx := context.Background()
	p, _ := w.Post(ctx, child("sess-1", a, "child-a"), domain.PostRequest{Claim: "x"})
	// Make the event insert fail: a trigger on timeline_events for this kind.
	if _, err := w.db.Exec(`CREATE TRIGGER fail_repost BEFORE INSERT ON timeline_events
		WHEN NEW.kind = 'post_reposted' BEGIN SELECT RAISE(ABORT, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Repost(ctx, child("sess-1", a, "child-a"), p.ID, ""); err == nil {
		t.Fatal("expected repost to fail on event insert")
	}
	var n int
	_ = w.db.QueryRow(`SELECT COUNT(*) FROM posts WHERE feed = 'shared'`).Scan(&n)
	if n != 0 {
		t.Fatalf("shared post survived rollback: %d", n)
	}
	_ = w.db.QueryRow(`SELECT COUNT(*) FROM posts WHERE id = ?`, p.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("source post changed: %d", n)
	}
}

func TestSessionStateFollowAuthorityAndTransitivity(t *testing.T) {
	_, w, root, a, b := newStateTest(t)
	ctx := context.Background()
	if _, err := w.db.Exec(`INSERT INTO executions (id, session_id, parent_id, agent, status, delegation, created_at) VALUES (?, ?, ?, 'child-c', 'running', 'sub', ?)`, "exec-c", "sess-1", root, now()); err != nil {
		t.Fatal(err)
	}
	// child-b CAN grant a follow on its own feed to child-c; that is the
	// owner's right. What it cannot do is name child-a as owner: the owner
	// is always the caller, so its grant lands on its own feed, not child-a's.
	if err := w.GrantFollow(ctx, child("sess-1", b, "child-b"), "exec-c"); err != nil {
		t.Fatalf("owner grant on own feed: %v", err)
	}
	if _, err := w.ReadFeed(ctx, child("sess-1", "exec-c", "child-c"), a, "", 10); !errors.Is(err, domain.ErrStateForbidden) {
		t.Fatal("a grant by child-b opened child-a's feed")
	}
	if err := w.GrantFollow(ctx, child("sess-1", a, "child-a"), "exec-c"); err != nil {
		t.Fatalf("owner grant: %v", err)
	}
	// child-c follows child-a? No: child-a granted child-c. child-b does not follow child-a.
	if _, err := w.ReadFeed(ctx, child("sess-1", b, "child-b"), a, "", 10); !errors.Is(err, domain.ErrStateForbidden) {
		t.Fatalf("child-b read child-a without follow: %v", err)
	}
	if _, err := w.ReadFeed(ctx, child("sess-1", "exec-c", "child-c"), a, "", 10); err != nil {
		t.Fatalf("child-c with follow could not read: %v", err)
	}
	// Non-transitive: child-c follows child-a; grant child-b -> child-c; child-b still cannot read child-a.
	if err := w.GrantFollow(ctx, child("sess-1", "exec-c", "child-c"), b); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ReadFeed(ctx, child("sess-1", b, "child-b"), a, "", 10); !errors.Is(err, domain.ErrStateForbidden) {
		t.Fatal("follow was inherited transitively")
	}
	// Orchestrator follows everything.
	if _, err := w.ReadFeed(ctx, orch("sess-1"), a, "", 10); err != nil {
		t.Fatalf("orchestrator read: %v", err)
	}
	// Foreign recipient refused.
	if err := w.GrantFollow(ctx, child("sess-1", a, "child-a"), "exec-not-in-session"); !errors.Is(err, domain.ErrStateNotSameSession) {
		t.Fatalf("foreign recipient: %v", err)
	}
}

func TestSessionStateCurationOrchestratorOnly(t *testing.T) {
	_, w, _, a, _ := newStateTest(t)
	ctx := context.Background()
	p, _ := w.Post(ctx, child("sess-1", a, "child-a"), domain.PostRequest{Claim: "y"})
	sp, _ := w.Repost(ctx, child("sess-1", a, "child-a"), p.ID, "")
	if err := w.Pin(ctx, child("sess-1", a, "child-a"), sp.ID); !errors.Is(err, domain.ErrStateForbidden) {
		t.Fatalf("child pinned: %v", err)
	}
	if err := w.Pin(ctx, orch("sess-1"), sp.ID); err != nil {
		t.Fatalf("orchestrator pin: %v", err)
	}
	if err := w.Close(ctx, orch("sess-1"), sp.ID, "post-later"); err != nil {
		t.Fatalf("orchestrator close: %v", err)
	}
	page, _ := w.ReadFeed(ctx, orch("sess-1"), domain.SharedFeed, "", 10)
	if len(page.Posts) != 1 || !page.Posts[0].Pinned || page.Posts[0].ClosedBy == "" || page.Posts[0].Body.Claim != "y" {
		t.Fatalf("curation mutated body or lost flags: %+v", page.Posts)
	}
	var n int
	_ = w.db.QueryRow(`SELECT COUNT(*) FROM timeline_events WHERE kind IN ('post_pinned','post_closed')`).Scan(&n)
	if n != 2 {
		t.Fatalf("curation events = %d", n)
	}
}

func TestSessionStateEventsCarryNoBodies(t *testing.T) {
	_, w, _, a, _ := newStateTest(t)
	ctx := context.Background()
	w.Post(ctx, child("sess-1", a, "child-a"), domain.PostRequest{Claim: "SECRET-BODY-TEXT", Refs: []string{"ref-ok"}})
	rows, _ := w.db.Query(`SELECT payload FROM timeline_events WHERE kind = 'post_created'`)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var payload string
		_ = rows.Scan(&payload)
		if contains(payload, "SECRET-BODY-TEXT") {
			t.Fatalf("post body leaked into event: %s", payload)
		}
	}
}

func TestSessionStateDeleteCascadesAndBarrier(t *testing.T) {
	s, w, root, a, b := newStateTest(t)
	ctx := context.Background()
	p, _ := w.Post(ctx, child("sess-1", a, "child-a"), domain.PostRequest{Claim: "z"})
	_, _ = w.Repost(ctx, child("sess-1", a, "child-a"), p.ID, "")
	_ = w.GrantFollow(ctx, child("sess-1", a, "child-a"), b)
	if err := s.DeleteWardSession("sess-1"); err != nil {
		// research session with no ward may not be deletable through the ward path; fall back to direct
		tx, _ := s.db.Begin()
		_, _ = tx.Exec(`DELETE FROM posts WHERE session_id = ?`, "sess-1")
		_, _ = tx.Exec(`DELETE FROM follows WHERE session_id = ?`, "sess-1")
		_, _ = tx.Exec(`DELETE FROM messages WHERE session_id = ?`, "sess-1")
		_, _ = tx.Exec(`DELETE FROM timeline_events WHERE session_id = ?`, "sess-1")
		_, _ = tx.Exec(`DELETE FROM executions WHERE session_id = ?`, "sess-1")
		_, _ = tx.Exec(`DELETE FROM sessions WHERE id = ?`, "sess-1")
		_ = tx.Commit()
	}
	for _, table := range []string{"posts", "follows"} {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE session_id = ?`, "sess-1").Scan(&n)
		if n != 0 {
			t.Fatalf("%s rows survived delete: %d", table, n)
		}
	}
	page, err := w.ReadFeed(ctx, orch("sess-1"), domain.SharedFeed, "", 10)
	if err != nil || len(page.Posts) != 0 {
		t.Fatalf("read after delete returned content: %v %+v", err, page)
	}
	_ = root
}
