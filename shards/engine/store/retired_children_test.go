package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestClearRetiresLegacyChildrenAndRejectsLateWrites(t *testing.T) {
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
	child, err := s.CreateChildExecution("research", root, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "old-child", SessionID: "research", ExecutionID: child, Role: "assistant", Content: "old"}); err != nil {
		t.Fatal(err)
	}
	before, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || !before.UnmarkedChild {
		t.Fatalf("legacy child not detected: %+v %v", before, err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "new-root", SessionID: "research", ExecutionID: root, Role: "assistant", Content: "new"}); err != nil {
		t.Fatal(err)
	}
	after, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || after.UnmarkedChild {
		t.Fatalf("cleared child contaminated new history: %+v %v", after, err)
	}
	late := Message{ID: "late-child", SessionID: "research", ExecutionID: child, Role: "assistant", Content: "late"}
	if _, err = s.Append(late); err == nil {
		t.Fatal("retired child accepted a new message")
	}
	if _, err = s.CreateChildExecution("research", child, "nested"); err == nil {
		t.Fatal("retired child created a descendant")
	}
	// Exercise the snapshot's defense in depth if a database was modified
	// outside the normal write path.
	if _, err = s.db.Exec(`DROP TRIGGER reject_retired_child_message_v1`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(late); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil || !strings.Contains(err.Error(), "late messages") {
		t.Fatalf("late child output accepted: %v", err)
	}
}

func TestRetiredChildrenDoNotExhaustActiveHistoryLimit(t *testing.T) {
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
	for i := 0; i < 8; i++ {
		if _, err = s.CreateChildExecution("research", root, fmt.Sprintf("worker-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 5, 4096); err != nil {
		t.Fatalf("retired executions counted against active limit: %v", err)
	}
}

func TestClearRetiresGuardedMCPSourcesFromSnapshot(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	if _, err := s.SaveChildMCPHistory(t.Context(), root, ref, "approved child source"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 1, 4096)
	if err != nil || len(snapshot.ChildMCPSources) != 0 || snapshot.UnmarkedChild {
		t.Fatalf("cleared MCP child remained active: %+v %v", snapshot, err)
	}
	if _, err = s.CreateAuditedChildExecution("research", ref.ExecutionID, "nested", root, ref.AttemptID); err == nil {
		t.Fatal("retired audited child created a descendant")
	}
}
