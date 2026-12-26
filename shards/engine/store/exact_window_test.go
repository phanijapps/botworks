package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestExactRootSnapshotRejectsWrongRootWithNoChildren(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.EnsureSession("other", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 10, 4096); err != nil {
		t.Fatalf("valid root rejected: %v", err)
	}
	for _, wrong := range []string{"missing", other} {
		if _, err = s.ExactRootSnapshot(t.Context(), "research", wrong, 10, 4096); err == nil || !strings.Contains(err.Error(), "ancestry") {
			t.Fatalf("wrong root %q accepted: %v", wrong, err)
		}
	}
}

func TestExactRootWindowBoundsApprovedBytesBeforeLoading(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "goal"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "tool", SessionID: "research", ExecutionID: root, Role: "tool", Content: strings.Repeat("private", 200000), ToolName: "fetch", ToolCallID: "c"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDelegationView("tool", "approved view", true); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ExactRootWindow(t.Context(), "research", root, 10, 1024)
	if err != nil || len(rows) != 2 || rows[1].Content != "approved view" {
		t.Fatalf("projection: %+v %v", rows, err)
	}
	if _, err = s.Append(Message{ID: "big", SessionID: "research", ExecutionID: root, Role: "user", Content: strings.Repeat("x", 2000)}); err != nil {
		t.Fatal(err)
	}
	rows, err = s.ExactRootWindow(t.Context(), "research", root, 10, 1024)
	if err == nil || !strings.Contains(err.Error(), "memory limit") || rows != nil {
		t.Fatalf("unbounded bytes: %d %v", len(rows), err)
	}
	rows, err = s.ExactRootWindow(t.Context(), "research", root, 2, 1<<20)
	if err == nil || !strings.Contains(err.Error(), "rows") || rows != nil {
		t.Fatalf("unbounded rows: %d %v", len(rows), err)
	}
}

func TestExactRootSnapshotScopesNestedChildFeedHistory(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.EnsureSession("other", "research")
	if err != nil {
		t.Fatal(err)
	}
	otherChild, err := s.CreateChildExecution("other", other, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "other-feed", SessionID: "other", ExecutionID: otherChild, Role: "tool", ToolName: "karta_read_feed"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "goal"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "root-feed", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "karta_read_feed"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 20, 4096)
	if err != nil || snapshot.FirstChildFeedSeq != 0 {
		t.Fatalf("unrelated feed affected snapshot: %+v %v", snapshot, err)
	}
	child, err := s.CreateChildExecution("research", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	nested, err := s.CreateChildExecution("research", child, "nested")
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.Append(Message{ID: "nested-intent", SessionID: "research", ExecutionID: nested, Role: "assistant", ToolCalls: `[{"id":"c","type":"function","function":{"name":"karta_read_feed","arguments":"{}"}}]`})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err = s.ExactRootSnapshot(t.Context(), "research", root, 20, 4096)
	if err != nil || snapshot.FirstChildFeedSeq != intent.Seq {
		t.Fatalf("nested child intent missing: %+v %v", snapshot, err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = s.ExactRootSnapshot(t.Context(), "research", root, 20, 4096)
	if err != nil || snapshot.FirstChildFeedSeq != 0 {
		t.Fatalf("clear retained child signal: %+v %v", snapshot, err)
	}
}

func TestExactRootSnapshotBoundsAndParsesChildIntents(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw           string
		wantFeed, wantError bool
	}{
		{"escaped feed name", `[{"function":{"name":"\u006barta_read_feed"}}]`, true, false},
		{"malformed", `[{`, false, true},
		{"missing name", `[{"function":{}}]`, false, true},
		{"oversized", strings.Repeat("x", 2048), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			root, err := s.EnsureSession("research", "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := s.CreateChildExecution("research", root, "worker")
			if err != nil {
				t.Fatal(err)
			}
			msg, err := s.Append(Message{ID: "intent", SessionID: "research", ExecutionID: child, Role: "assistant", ToolCalls: tc.raw})
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 10, 1024)
			if (err != nil) != tc.wantError {
				t.Fatalf("snapshot error=%v wantError=%v", err, tc.wantError)
			}
			if tc.wantFeed && snapshot.FirstChildFeedSeq != msg.Seq {
				t.Fatalf("escaped feed was missed: %+v", snapshot)
			}
		})
	}
}

func TestExactRootSnapshotRejectsDetachedExecutionAndExcessChildRows(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateChildExecution("research", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if _, err = s.Append(Message{ID: fmt.Sprintf("child-%d", i), SessionID: "research", ExecutionID: child, Role: "assistant", Content: "work"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 3, 4096); err == nil || !strings.Contains(err.Error(), "child history") {
		t.Fatalf("excess child rows accepted: %v", err)
	}
	other, err := s.EnsureSession("other", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO executions(id,session_id,parent_id,agent,status,delegation,created_at) VALUES('detached','research',?,'worker','running','worker',?)`, other, now()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 20, 4096); err == nil || !strings.Contains(err.Error(), "ancestry") {
		t.Fatalf("detached child accepted: %v", err)
	}
}
