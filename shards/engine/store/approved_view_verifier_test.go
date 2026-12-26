package store

import (
	"context"
	"testing"
)

// TestApprovedViewVerifierScopesToOwnExecutionAndApprovedOnly proves the
// excerpt guard: a child cites only approved views in its own execution; a
// denied view, a foreign execution's view, and an unknown ref never resolve;
// the orchestrator may cite any approved view in the session.
func TestApprovedViewVerifierScopesToOwnExecutionAndApprovedOnly(t *testing.T) {
	s, w, root, a, b := newStateTest(t)
	ctx := context.Background()
	// Approved view for child-a (readable) and a denied one (unreadable).
	approvedID, deniedID := "msg-approved", "msg-denied"
	for _, m := range []struct{ id, exec, content string }{{approvedID, a, "the bulletin reported 401"}, {deniedID, a, "SECRET denied bytes"}} {
		if _, err := s.db.Exec(`INSERT INTO messages (id, session_id, execution_id, seq, role, content, created_at) VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE session_id = ?), 'tool', ?, ?)`,
			m.id, "sess-1", m.exec, "sess-1", m.content, now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveDelegationView(approvedID, "the bulletin reported 401", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDelegationView(deniedID, "", false); err != nil {
		t.Fatal(err)
	}
	v := s.NewApprovedViewVerifier()
	ca := child("sess-1", a, "child-a")
	cb := child("sess-1", b, "child-b")
	// Good excerpt, own execution, approved view.
	if ok, err := v.VerifyExcerpt(ctx, ca, approvedID, "reported 401"); err != nil || !ok {
		t.Fatalf("own approved excerpt refused: %v %v", ok, err)
	}
	// Substring must be exact.
	if ok, _ := v.VerifyExcerpt(ctx, ca, approvedID, "reported 417"); ok {
		t.Fatal("invented number accepted as excerpt")
	}
	// A peer's execution cannot cite child-a's view.
	if ok, _ := v.VerifyExcerpt(ctx, cb, approvedID, "reported 401"); ok {
		t.Fatal("peer cited another execution's approved view")
	}
	// A denied view never resolves.
	if ok, _ := v.VerifyExcerpt(ctx, ca, deniedID, "SECRET"); ok {
		t.Fatal("denied view resolved")
	}
	// Unknown ref.
	if ok, _ := v.VerifyExcerpt(ctx, ca, "msg-nope", "x"); ok {
		t.Fatal("unknown ref resolved")
	}
	// Orchestrator may cite any approved view in the session.
	if ok, err := v.VerifyExcerpt(ctx, orch("sess-1"), approvedID, "reported 401"); err != nil || !ok {
		t.Fatalf("orchestrator excerpt refused: %v %v", ok, err)
	}
	_ = root
	_ = w
}
