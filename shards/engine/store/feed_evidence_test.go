package store

import (
	"encoding/json"
	"testing"

	"zbot/zh/domain"
)

func TestFeedEvidenceChecksSourceRecipientAndExactPosts(t *testing.T) {
	t.Parallel()
	s, writer, root, author, reader := newStateTest(t)
	authorActor := child("sess-1", author, "child-a")
	readerActor := child("sess-1", reader, "child-b")
	post, err := writer.Post(t.Context(), authorActor, domain.PostRequest{Claim: "private evidence"})
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.GrantFollow(t.Context(), authorActor, reader); err != nil {
		t.Fatal(err)
	}
	page, err := writer.ReadFeed(t.Context(), readerActor, author, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "feed-result", SessionID: "sess-1", ExecutionID: reader, Role: "tool", ToolName: "karta_read_feed"}); err != nil {
		t.Fatal(err)
	}
	ref, err := s.SaveFeedHistoryReference(t.Context(), readerActor, "feed-result", author, string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	rootActor := domain.Actor{SessionID: "sess-1", ExecutionID: root, Agent: "root", Orchestrator: true}
	origins := []FeedOriginActor{{ExecutionID: reader, ParentID: root, Agent: "child-b", Depth: 1}}
	evidence, err := s.SnapshotFeedEvidence(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{rootActor}, origins)
	if err != nil || len(evidence) != 1 || evidence[0].Text != string(encoded) {
		t.Fatalf("approved feed evidence: %+v %v", evidence, err)
	}
	intruder, err := s.CreateGuardedChildExecution("sess-1", root, "intruder")
	if err != nil {
		t.Fatal(err)
	}
	if evidence, err = s.SnapshotFeedEvidence(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{rootActor, child("sess-1", intruder, "intruder")}, origins); err == nil || evidence != nil {
		t.Fatal("private feed was returned to an unauthorized recipient")
	}
	if _, err = s.db.Exec(`DELETE FROM follows WHERE session_id=? AND follower_execution_id=? AND feed=?`, "sess-1", reader, author); err != nil {
		t.Fatal(err)
	}
	if evidence, err = s.SnapshotFeedEvidence(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{rootActor}, origins); err == nil || evidence != nil {
		t.Fatal("revoked source feed was returned")
	}
	if err = writer.GrantFollow(t.Context(), authorActor, reader); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE posts SET body=? WHERE id=?`, `{"claim":"changed"}`, post.ID); err != nil {
		t.Fatal(err)
	}
	if evidence, err = s.SnapshotFeedEvidence(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{rootActor}, origins); err == nil || evidence != nil {
		t.Fatal("changed post was returned")
	}
}
