package store

import (
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestStagedRepostChecksInspectedSourceAndAuthorization(t *testing.T) {
	s, state, _, childA, childB := newStateTest(t)
	actor := child("sess-1", childA, "child-a")
	post, err := state.Post(t.Context(), actor, domain.PostRequest{Claim: "original evidence"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := state.PrepareRepost(t.Context(), child("sess-1", childB, "child-b"), post.ID, ""); err == nil {
		t.Fatal("foreign private post inspected")
	}
	original, candidate, err := state.PrepareRepost(t.Context(), actor, post.ID, "note")
	if err != nil || !strings.Contains(candidate, "original evidence") || !strings.Contains(candidate, "note") {
		t.Fatalf("candidate %q: %v", candidate, err)
	}
	if _, err := s.db.Exec(`UPDATE posts SET body = ? WHERE id = ?`, `{"claim":"changed"}`, post.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := state.CommitRepost(t.Context(), actor, post.ID, "note", original); err == nil {
		t.Fatal("changed source promoted")
	}
	page, err := state.ReadFeed(t.Context(), orch("sess-1"), domain.SharedFeed, "", 50)
	if err != nil || len(page.Posts) != 0 {
		t.Fatalf("changed source visible: %+v %v", page, err)
	}
}
