package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestFeedHistoryRechecksVisibilityAndPostIdentity(t *testing.T) {
	t.Parallel()
	s, w, _, author, reader := newStateTest(t)
	authorActor := child("sess-1", author, "child-a")
	readerActor := child("sess-1", reader, "child-b")
	post, err := w.Post(t.Context(), authorActor, domain.PostRequest{Claim: "private evidence"})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.GrantFollow(t.Context(), authorActor, reader); err != nil {
		t.Fatal(err)
	}
	page, err := w.ReadFeed(t.Context(), readerActor, author, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Append(Message{ID: "feed-result", SessionID: "sess-1", ExecutionID: reader, Role: "tool", ToolName: "karta_read_feed", Content: string(encoded)})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveFeedHistory(t.Context(), readerActor, "feed-result", author, string(encoded)); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.ReadFeedHistory(t.Context(), readerActor, "feed-result")
	if err != nil || !found || got != string(encoded) {
		t.Fatalf("read: %t %v %q", found, err, got)
	}
	if ok, err := s.NewApprovedViewVerifier().VerifyExcerpt(t.Context(), readerActor, "feed-result", "private evidence"); err != nil || ok {
		t.Fatalf("feed became owned excerpt: %t %v", ok, err)
	}
	if _, _, err = s.ReadFeedHistory(t.Context(), child("sess-1", author, "child-a"), "feed-result"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DELETE FROM follows WHERE session_id=? AND follower_execution_id=? AND feed=?`, "sess-1", reader, author); err != nil {
		t.Fatal(err)
	}
	if _, found, err = s.ReadFeedHistory(t.Context(), readerActor, "feed-result"); found || !errors.Is(err, domain.ErrStateForbidden) {
		t.Fatalf("revoked: %t %v", found, err)
	}
	if err = w.GrantFollow(t.Context(), authorActor, reader); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE posts SET body=? WHERE id=?`, `{"claim":"changed"}`, post.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err = s.ReadFeedHistory(t.Context(), readerActor, "feed-result"); found || err == nil {
		t.Fatalf("changed post accepted: %t %v", found, err)
	}
	if _, err = s.db.Exec(`UPDATE posts SET body=? WHERE id=?`, strings.Repeat("x", maxFeedHistoryBytes+1), post.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err = s.ReadFeedHistory(t.Context(), readerActor, "feed-result"); found || err == nil || !strings.Contains(err.Error(), "exceeds safety limit") {
		t.Fatalf("oversized changed post accepted: %t %v", found, err)
	}
}

func TestFeedHistoryRejectsUnapprovedLegacyAndOversizedPages(t *testing.T) {
	t.Parallel()
	s, _, root, _, _ := newStateTest(t)
	actor := domain.Actor{SessionID: "sess-1", ExecutionID: root, Agent: "root", Orchestrator: true}
	if _, err := s.Append(Message{ID: "legacy-feed", SessionID: "sess-1", ExecutionID: root, Role: "tool", ToolName: "karta_read_feed", Content: `{"posts":null}`}); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.ReadFeedHistory(t.Context(), actor, "legacy-feed"); err != nil || found {
		t.Fatalf("legacy promoted: %t %v", found, err)
	}
	if err := s.SaveFeedHistory(t.Context(), actor, "legacy-feed", "shared", strings.Repeat("x", maxFeedHistoryBytes+1)); err == nil {
		t.Fatal("oversized page saved")
	}
}

func TestFeedHistoryCannotAppearOrChangeAfterSnapshot(t *testing.T) {
	t.Parallel()
	s, w, root, _, _ := newStateTest(t)
	actor := domain.Actor{SessionID: "sess-1", ExecutionID: root, Agent: "root", Orchestrator: true}
	if _, err := s.Append(Message{ID: "feed", SessionID: "sess-1", ExecutionID: root, Role: "tool", ToolName: "karta_read_feed", Content: "raw"}); err != nil {
		t.Fatal(err)
	}
	before, err := s.ExactRootWindow(t.Context(), "sess-1", root, 10, 1024)
	if err != nil || len(before) != 1 {
		t.Fatalf("snapshot: %+v %v", before, err)
	}
	if before[0].FeedHistoryRowID != 0 {
		t.Fatal("unapproved feed appeared in snapshot")
	}
	page, err := w.ReadFeed(t.Context(), actor, "shared", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveFeedHistory(t.Context(), actor, "feed", "shared", string(body)); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.ReadFeedHistoryVersioned(t.Context(), actor, "feed", before[0].FeedHistoryRowID, before[0].FeedHistoryBytes, before[0].FeedHistoryDigest); found || err == nil {
		t.Fatalf("late feed approval accepted: %t %v", found, err)
	}
	after, err := s.ExactRootWindow(t.Context(), "sess-1", root, 10, 1024)
	if err != nil || after[0].FeedHistoryRowID == 0 {
		t.Fatalf("approved snapshot: %+v %v", after, err)
	}
	if _, found, err := s.ReadFeedHistoryVersioned(t.Context(), actor, "feed", after[0].FeedHistoryRowID, after[0].FeedHistoryBytes, after[0].FeedHistoryDigest); err != nil || !found {
		t.Fatalf("matching approval refused: %t %v", found, err)
	}
	if _, err = s.db.Exec(`UPDATE feed_history_views SET view=replace(view,'null','true') WHERE message_id='feed'`); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.ReadFeedHistoryVersioned(t.Context(), actor, "feed", after[0].FeedHistoryRowID, after[0].FeedHistoryBytes, after[0].FeedHistoryDigest); found || err == nil || !strings.Contains(err.Error(), "changed after") {
		t.Fatalf("same-size changed feed approved: %t %v", found, err)
	}
}

func TestFeedHistoryUpgradeFromVersionFive(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TABLE feed_history_views`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`PRAGMA user_version=5`); err != nil {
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
	var version int
	if err = s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != SchemaVersion {
		t.Fatalf("version: %d %v", version, err)
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM feed_history_views`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("history table: %d %v", count, err)
	}
}

func TestFeedHistoryReauthorizesAfterRestart(t *testing.T) {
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
	actor := domain.Actor{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}
	writer := s.SessionStateOf().Writer(nil)
	if _, err = writer.Post(t.Context(), actor, domain.PostRequest{Claim: "remembered finding"}); err != nil {
		t.Fatal(err)
	}
	page, err := writer.ReadFeed(t.Context(), actor, domain.OrchestratorFeed, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "feed", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "karta_read_feed", Content: string(body)}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveFeedHistory(t.Context(), actor, "feed", domain.OrchestratorFeed, string(body)); err != nil {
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
	rows, err := s.ExactRootWindow(t.Context(), "research", root, 10, 4096)
	if err != nil || len(rows) != 1 {
		t.Fatalf("snapshot: %+v %v", rows, err)
	}
	view, found, err := s.ReadFeedHistoryVersioned(t.Context(), actor, "feed", rows[0].FeedHistoryRowID, rows[0].FeedHistoryBytes, rows[0].FeedHistoryDigest)
	if err != nil || !found || view != string(body) {
		t.Fatalf("restart: %t %v %q", found, err, view)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if _, found, err = s.ReadFeedHistory(t.Context(), actor, "feed"); err != nil || found {
		t.Fatalf("feed survived clear: %t %v", found, err)
	}
}
