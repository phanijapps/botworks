package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func seedMessage(t *testing.T, s *Store, id, exec, role, content, callID, toolCalls string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO messages (id, session_id, execution_id, seq, role, content, tool_call_id, tool_calls, created_at)
		VALUES (?, 'sess-1', ?, (SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE session_id = 'sess-1'), ?, ?, ?, ?, ?)`,
		id, exec, role, content, nullStr(callID), nullStr(toolCalls), now()); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

func TestReadApprovedMessageAuthorizationMatrix(t *testing.T) {
	s, w, root, a, b := newStateTest(t)
	ctx := context.Background()
	// child-a: a user task, an intent row, and a tool result with an approved projection.
	seedMessage(t, s, "m-user", root, "user", "Reconcile indicator M, fiscal years 2020-2024 only", "", "")
	seedMessage(t, s, "m-intent", a, "assistant", "", "", `[{"id":"call-1","name":"search","arguments":"{\"q\":\"x\"}"}]`)
	seedMessage(t, s, "m-result", a, "tool", "the bulletin reported 401", "call-1", "")
	seedMessage(t, s, "m-denied", a, "tool", "SECRET denied bytes", "call-9", "")
	seedMessage(t, s, "m-legacy", a, "tool", "LEGACY RAW no projection", "call-8", "")
	if err := s.SaveDelegationView("m-result", "the bulletin reported 401", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDelegationView("m-denied", "", false); err != nil {
		t.Fatal(err)
	}
	_ = w

	// Child reads its own approved tool result, and gets the matching intent.
	p, err := s.ReadApprovedMessage(ctx, "sess-1", a, false, "m-result", 0)
	if err != nil || p.Content != "the bulletin reported 401" || p.CounterpartID != "m-intent" || p.CallID != "call-1" {
		t.Fatalf("own approved read: %v %+v", err, p)
	}
	// A child cannot read another execution's message.
	if _, err := s.ReadApprovedMessage(ctx, "sess-1", b, false, "m-result", 0); !errors.Is(err, ErrMessageUnreadable) {
		t.Fatalf("cross-execution read: %v", err)
	}
	// A denied projection never resolves, even for its own execution.
	if _, err := s.ReadApprovedMessage(ctx, "sess-1", a, false, "m-denied", 0); !errors.Is(err, ErrMessageUnreadable) {
		t.Fatalf("denied projection resolved: %v", err)
	}
	// A raw row with no projection (legacy) never resolves.
	if _, err := s.ReadApprovedMessage(ctx, "sess-1", a, false, "m-legacy", 0); !errors.Is(err, ErrMessageUnreadable) {
		t.Fatalf("legacy raw row resolved: %v", err)
	}
	// Unknown ID, wrong session, negative offset: all unreadable, no metadata.
	for _, c := range []struct {
		sess, exec, id string
		off            int
	}{{"sess-1", a, "nope", 0}, {"sess-other", a, "m-result", 0}, {"sess-1", a, "m-result", -1}} {
		if _, err := s.ReadApprovedMessage(ctx, c.sess, c.exec, false, c.id, c.off); !errors.Is(err, ErrMessageUnreadable) {
			t.Fatalf("case %+v: %v", c, err)
		}
	}
	// The orchestrator reads anything in the session, including the user task
	// (no projection needed: user rows were never redacted) and another
	// execution's approved result.
	if p, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, "m-user", 0); err != nil || !strings.Contains(p.Content, "2020-2024") {
		t.Fatalf("orchestrator user read: %v %+v", err, p)
	}
	if _, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, "m-result", 0); err != nil {
		t.Fatalf("orchestrator cross-exec read: %v", err)
	}
	// Even the orchestrator cannot read a denied projection.
	if _, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, "m-denied", 0); !errors.Is(err, ErrMessageUnreadable) {
		t.Fatal("orchestrator read a denied projection")
	}
}

func TestReadApprovedMessagePagesUTF8Safely(t *testing.T) {
	s, _, root, _, _ := newStateTest(t)
	ctx := context.Background()
	// Multi-byte runes so a naive byte cut would split one.
	long := strings.Repeat("測試 texto — ", 700) // 14 bytes per repeat, 3-byte runes
	seedMessage(t, s, "m-long", root, "user", long, "", "")
	var got strings.Builder
	off := 0
	pages := 0
	for {
		p, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, "m-long", off)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		if !utf8.ValidString(p.Content) {
			t.Fatalf("page %d split a rune", pages)
		}
		if len(p.Content) > MessagePageBytes {
			t.Fatalf("page %d over cap: %d", pages, len(p.Content))
		}
		got.WriteString(p.Content)
		pages++
		if p.NextOffset == 0 {
			break
		}
		if p.NextOffset <= off {
			t.Fatal("next offset did not advance")
		}
		off = p.NextOffset
		if pages > 50 {
			t.Fatal("pagination did not terminate")
		}
	}
	if got.String() != long {
		t.Fatal("paged read lost or altered content")
	}
	// Exact EOF: an offset at len(long) yields an empty page with no next.
	p, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, "m-long", len(long))
	if err != nil || p.Content != "" || p.NextOffset != 0 {
		t.Fatalf("read at exact EOF: %v %+v", err, p)
	}
	// An offset inside the final rune backs up to a rune start (never splits).
	p, _ = s.ReadApprovedMessage(ctx, "sess-1", "", true, "m-long", len(long)-1)
	if !utf8.ValidString(p.Content) {
		t.Fatal("offset inside a rune produced invalid UTF-8")
	}
}

// TestReadApprovedMessageCrossExecutionScope: the orchestrator may reopen an
// approved PROJECTION from a child (a tool result) but never the child's
// user/assistant rows — that is the child's private history — and no one
// reads system rows by ID. A mid-rune start offset is normalized.
func TestReadApprovedMessageCrossExecutionScope(t *testing.T) {
	s, _, _, a, _ := newStateTest(t)
	ctx := context.Background()
	seedMessage(t, s, "c-user", a, "user", "child private instruction", "", "")
	seedMessage(t, s, "c-assist", a, "assistant", "child private draft", "", "")
	seedMessage(t, s, "c-sys", a, "system", "SECRET system policy", "", "")
	seedMessage(t, s, "c-result", a, "tool", "approved child finding", "cx", "")
	if err := s.SaveDelegationView("c-result", "approved child finding", true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"c-user", "c-assist", "c-sys"} {
		if _, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, id, 0); !errors.Is(err, ErrMessageUnreadable) {
			t.Fatalf("orchestrator read a child's %s row: %v", id, err)
		}
	}
	if p, err := s.ReadApprovedMessage(ctx, "sess-1", "", true, "c-result", 0); err != nil || p.Content != "approved child finding" {
		t.Fatalf("orchestrator could not read an approved child projection: %v %+v", err, p)
	}
	// A system row is never readable by its own execution either.
	if _, err := s.ReadApprovedMessage(ctx, "sess-1", a, false, "c-sys", 0); !errors.Is(err, ErrMessageUnreadable) {
		t.Fatal("system row readable by its own execution")
	}
	// Mid-rune start offset is normalized to the rune boundary.
	seedMessage(t, s, "c-runes", a, "user", strings.Repeat("é", 50), "", "")
	p, err := s.ReadApprovedMessage(ctx, "sess-1", a, false, "c-runes", 1) // inside the first 'é'
	if err != nil || !utf8.ValidString(p.Content) || len(p.Content) == 0 {
		t.Fatalf("mid-rune offset not normalized: %v %q", err, p.Content)
	}
}
