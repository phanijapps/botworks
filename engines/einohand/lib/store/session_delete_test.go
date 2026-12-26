package store

import (
	"errors"
	"testing"
)

func TestDeleteWardSessionIsAtomicAndScoped(t *testing.T) {
	t.Parallel()
	s := openMem(t)
	seed := func(id string) string {
		t.Helper()
		root, err := s.EnsureSession(id, "research")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetSessionWard(id, "india-analysis"); err != nil {
			t.Fatal(err)
		}
		child, err := s.CreateChildExecution(id, root, "researcher")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateChildExecution(id, child, "checker"); err != nil {
			t.Fatal(err)
		}
		for _, row := range []Message{
			{ID: id + "-summary", SessionID: id, ExecutionID: root, Role: "summary", Content: "summary"},
			{ID: id + "-tool", SessionID: id, ExecutionID: child, Role: "tool", Content: "raw"},
		} {
			if _, err := s.Append(row); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.db.Exec(`INSERT INTO delegation_result_views (message_id, view, readable) VALUES (?, 'view', 1)`, id+"-tool"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO compactions (id, session_id, execution_id, base_seq, summary_message_id, tokens_before, tokens_after, created_at) VALUES (?, ?, ?, 1, ?, 100, 20, ?)`, id, id, root, id+"-summary", now()); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(Event{ID: id + "-event", SessionID: id, ExecutionID: child, Kind: "tool_call", Payload: "{}"}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	assertCounts := func(id string, want []int) {
		t.Helper()
		for i, query := range []string{
			`SELECT count(*) FROM sessions WHERE id = ?`,
			`SELECT count(*) FROM executions WHERE session_id = ?`,
			`SELECT count(*) FROM messages WHERE session_id = ?`,
			`SELECT count(*) FROM compactions WHERE session_id = ?`,
			`SELECT count(*) FROM timeline_events WHERE session_id = ?`,
			`SELECT count(*) FROM delegation_result_views WHERE message_id = ? || '-tool'`,
		} {
			var got int
			if err := s.db.QueryRow(query, id).Scan(&got); err != nil || got != want[i] {
				t.Fatalf("%s count [%d] = %d, want %d (%v)", id, i, got, want[i], err)
			}
		}
	}
	id, other := seed("delete-me"), seed("keep-me")
	full := []int{1, 3, 2, 1, 1, 1}
	assertCounts(id, full)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_session_delete BEFORE DELETE ON sessions
		WHEN OLD.id = 'delete-me' BEGIN SELECT RAISE(ABORT, 'forced final write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWardSession(id); err == nil {
		t.Fatal("expected failure on the final delete")
	}
	assertCounts(id, full)
	if _, err := s.db.Exec(`DROP TRIGGER reject_session_delete`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWardSession(id); err != nil {
		t.Fatal(err)
	}
	assertCounts(id, []int{0, 0, 0, 0, 0, 0})
	assertCounts(other, full)
	if err := s.DeleteWardSession(id); !errors.Is(err, ErrSessionMissing) {
		t.Fatalf("second delete should report missing, got %v", err)
	}
}

// An unbound research session (a New Research shell that never entered a
// ward) is an ordinary session and IS deletable. Protecting "unbound" was
// a rule from when the only unbound session was the one persistent shell;
// it made every abandoned shell undeletable forever (2026-12-01).
func TestDeleteUnboundResearchSessionIsAllowed(t *testing.T) {
	t.Parallel()
	s := openMem(t)
	id := "research-shell-unbound"
	root, err := s.EnsureSession(id, "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "m1", SessionID: id, ExecutionID: root, Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWardSession(id); err != nil {
		t.Fatalf("unbound research session should be deletable, got %v", err)
	}
	if sess, _ := s.Session(id); sess != nil {
		t.Fatal("session still present after delete")
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM executions WHERE session_id = ?`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("execution rows survived deletion: n=%d err=%v", n, err)
	}
	// The fixtures stay protected.
	for _, protected := range []string{"default", "ward-x"} {
		if _, err := s.EnsureSession(protected, "research"); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteWardSession(protected); !errors.Is(err, ErrSessionProtected) {
			t.Fatalf("%s should be protected, got %v", protected, err)
		}
	}
}
