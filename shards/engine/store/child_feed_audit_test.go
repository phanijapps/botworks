package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestChildFeedAuditRestoresAndDetectsMissingPage(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	childID, err := s.CreateGuardedChildExecution("research", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	actor := domain.Actor{SessionID: "research", ExecutionID: childID, Agent: "worker"}
	writer := s.SessionStateOf().Writer(nil)
	if _, err = writer.Post(t.Context(), actor, domain.PostRequest{Claim: "source"}); err != nil {
		t.Fatal(err)
	}
	page, err := writer.ReadFeed(t.Context(), actor, childID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "feed", SessionID: "research", ExecutionID: childID, Role: "tool", ToolName: "karta_read_feed", Content: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveFeedHistory(t.Context(), actor, "feed", childID, string(encoded)); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || snapshot.UnmarkedChild || len(snapshot.ChildFeeds) != 1 || len(snapshot.ChildFeeds[0].Origins) != 1 || snapshot.ChildFeeds[0].Origins[0].ExecutionID != childID {
		t.Fatalf("child feed audit not restored: %+v %v", snapshot, err)
	}
	if _, err = s.db.Exec(`DELETE FROM feed_history_views WHERE message_id='feed'`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil || !strings.Contains(err.Error(), "occurrence") {
		t.Fatalf("missing source page accepted: %v", err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err != nil {
		t.Fatalf("whole-session clear retained tombstone: %v", err)
	}
}

func TestChildFeedAuditCreationRollsBackOnFailure(t *testing.T) {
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
	if _, err = s.db.Exec(`CREATE TRIGGER reject_child_audit BEFORE INSERT ON guarded_child_feed_audits BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateGuardedChildExecution("research", root, "worker"); err == nil {
		t.Fatal("child created without audit marker")
	}
	var count int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM executions WHERE session_id='research' AND parent_id IS NOT NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial child creation: %d %v", count, err)
	}
}

func TestChildFeedAuditUpgradeDoesNotBackfillLegacyChildren(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateGuardedChildExecution("research", root, "legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TABLE guarded_child_feed_occurrences`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TABLE guarded_child_feed_audits`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`PRAGMA user_version=7`); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || !snapshot.UnmarkedChild {
		t.Fatalf("legacy child incorrectly promoted: %+v %v", snapshot, err)
	}
}

func TestGenericChildAndVersionOneAuditAreNotTrusted(t *testing.T) {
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
	if _, err = s.db.Exec(`INSERT INTO child_feed_audits(execution_id,session_id,parent_id,agent,version) VALUES(?,?,?,?,1)`, child, "research", root, "worker"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || !snapshot.UnmarkedChild {
		t.Fatalf("generic child incorrectly trusted: %+v %v", snapshot, err)
	}
}

func TestEmptyActiveTreeStillRejectsOrphanedChildAudit(t *testing.T) {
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
	child, err := s.CreateGuardedChildExecution("research", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DELETE FROM executions WHERE id=?`, child); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("empty-tree preflight missed orphaned audit")
	}
}

func TestEmptyActiveTreeRejectsRetainedFeedTombstone(t *testing.T) {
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
	child, err := s.CreateGuardedChildExecution("research", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO guarded_child_feed_occurrences(message_id,execution_id,session_id,page_rowid,page_bytes,page_digest) VALUES('missing',?,'research',1,0,?)`, child, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO retired_session_children_v1(session_id,execution_id) VALUES('research',?)`, child); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("empty-tree preflight missed retained feed tombstone")
	}
}
