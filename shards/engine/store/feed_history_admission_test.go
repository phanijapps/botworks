package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestFeedAdmissionChecksEveryReaderAndExactPage(t *testing.T) {
	t.Parallel()
	s, writer, rootID, authorID, childID := newStateTest(t)
	root := domain.Actor{SessionID: "sess-1", ExecutionID: rootID, Agent: "root", Orchestrator: true}
	author := child("sess-1", authorID, "child-a")
	reader := child("sess-1", childID, "child-b")
	post, err := writer.Post(t.Context(), author, domain.PostRequest{Claim: "private evidence"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := writer.ReadFeed(t.Context(), root, authorID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "saved-feed", SessionID: root.SessionID, ExecutionID: rootID, Role: "tool", ToolName: "karta_read_feed", Content: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveFeedHistory(t.Context(), root, "saved-feed", authorID, string(encoded)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ExactRootWindow(t.Context(), root.SessionID, rootID, 10, 4096)
	if err != nil || len(rows) != 1 {
		t.Fatalf("history: %+v %v", rows, err)
	}
	row := rows[0]
	ref := FeedHistoryReference{MessageID: row.ID, SessionID: row.SessionID, ExecutionID: row.ExecutionID, RowID: row.FeedHistoryRowID, Bytes: row.FeedHistoryBytes, Digest: row.FeedHistoryDigest}
	bound := false
	bind := func() error { bound = true; return nil }
	// A forged orchestrator flag on a child cannot grant access.
	reader.Orchestrator = true
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root, reader}, nil, bind); err == nil || bound {
		t.Fatalf("unauthorized child admitted: bound=%v err=%v", bound, err)
	}
	if err = writer.GrantFollow(t.Context(), author, childID); err != nil {
		t.Fatal(err)
	}
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root, reader}, nil, bind); err != nil || !bound {
		t.Fatalf("authorized child rejected: bound=%v err=%v", bound, err)
	}
	nestedID, err := s.CreateGuardedChildExecution(root.SessionID, childID, "nested")
	if err != nil {
		t.Fatal(err)
	}
	nested := child(root.SessionID, nestedID, "nested")
	bound = false
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root, reader, nested}, nil, bind); err == nil || bound {
		t.Fatalf("unauthorized nested child admitted: bound=%v err=%v", bound, err)
	}
	if err = writer.GrantFollow(t.Context(), author, nestedID); err != nil {
		t.Fatal(err)
	}
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root, reader, nested}, nil, bind); err != nil || !bound {
		t.Fatalf("authorized chain rejected: bound=%v err=%v", bound, err)
	}
	// A live admission binds while revocation waits for the SQLite lease.
	entered, release, admissionDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		admissionDone <- s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root, reader}, nil, func() error { close(entered); <-release; return nil })
	}()
	<-entered
	revoked := make(chan error, 1)
	go func() {
		_, err := s.db.Exec(`DELETE FROM follows WHERE session_id=? AND follower_execution_id=? AND feed=?`, root.SessionID, childID, authorID)
		revoked <- err
	}()
	select {
	case err := <-revoked:
		close(release)
		<-admissionDone
		t.Fatalf("revocation bypassed admission lease: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-admissionDone; err != nil {
		t.Fatal(err)
	}
	if err := <-revoked; err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root, reader}, nil, bind); err == nil || bound {
		t.Fatalf("revoked child admitted: bound=%v err=%v", bound, err)
	}
	if _, err = s.db.Exec(`UPDATE posts SET body=? WHERE id=?`, strings.Repeat("x", maxFeedHistoryBytes+1), post.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root}, nil, bind); err == nil || !strings.Contains(err.Error(), "exceeds safety limit") {
		t.Fatalf("oversized changed post admitted: %v", err)
	}
	if err = s.ClearSession(root.SessionID); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root}, nil, bind); err == nil || bound {
		t.Fatalf("cleared feed admitted: bound=%v err=%v", bound, err)
	}
}

func TestFeedAdmissionHonorsCancellationDuringWriteContention(t *testing.T) {
	t.Parallel()
	s, _, rootID, _, _ := newStateTest(t)
	conn, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err = conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), "ROLLBACK") }()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	ref := FeedHistoryReference{MessageID: "x", SessionID: "sess-1", ExecutionID: rootID, RowID: 1, Bytes: 1, Digest: strings.Repeat("0", 64)}
	root := domain.Actor{SessionID: "sess-1", ExecutionID: rootID}
	bound := false
	err = s.WithFeedHistoryAdmission(ctx, []FeedHistoryReference{ref}, []domain.Actor{root}, nil, func() error { bound = true; return nil })
	if err == nil || bound || time.Since(start) > 2*time.Second {
		t.Fatalf("contended admission did not stop promptly: bound=%v err=%v elapsed=%v", bound, err, time.Since(start))
	}
}

func TestFeedAdmissionRechecksOriginalAncestorChain(t *testing.T) {
	t.Parallel()
	s, writer, rootID, authorID, middleID := newStateTest(t)
	root := domain.Actor{SessionID: "sess-1", ExecutionID: rootID, Agent: "root", Orchestrator: true}
	author := child(root.SessionID, authorID, "child-a")
	middle := child(root.SessionID, middleID, "child-b")
	leafID, err := s.CreateGuardedChildExecution(root.SessionID, middleID, "leaf")
	if err != nil {
		t.Fatal(err)
	}
	leaf := child(root.SessionID, leafID, "leaf")
	if _, err = writer.Post(t.Context(), author, domain.PostRequest{Claim: "nested private source"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{middleID, leafID} {
		if err = writer.GrantFollow(t.Context(), author, id); err != nil {
			t.Fatal(err)
		}
	}
	page, err := writer.ReadFeed(t.Context(), leaf, authorID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "nested-feed", SessionID: root.SessionID, ExecutionID: leafID, Role: "tool", ToolName: "karta_read_feed", Content: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	ref, err := s.SaveFeedHistoryReference(t.Context(), leaf, "nested-feed", authorID, string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	origins := []FeedOriginActor{{ExecutionID: middleID, ParentID: rootID, Agent: middle.Agent, Depth: 1}, {ExecutionID: leafID, ParentID: middleID, Agent: leaf.Agent, Depth: 2}}
	bound := false
	bind := func() error { bound = true; return nil }
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root}, origins, bind); err != nil || !bound {
		t.Fatalf("valid source chain refused: bound=%v err=%v", bound, err)
	}
	if _, err = s.db.Exec(`DELETE FROM follows WHERE session_id=? AND follower_execution_id=? AND feed=?`, root.SessionID, middleID, authorID); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root}, origins, bind); err == nil || !strings.Contains(err.Error(), "source chain") || bound {
		t.Fatalf("revoked source ancestor admitted: bound=%v err=%v", bound, err)
	}
	if err = writer.GrantFollow(t.Context(), author, middleID); err != nil {
		t.Fatal(err)
	}
	origins[1].ParentID = authorID
	if err = s.WithFeedHistoryAdmission(t.Context(), []FeedHistoryReference{ref}, []domain.Actor{root}, origins, bind); err == nil || bound {
		t.Fatalf("forged source ancestry admitted: bound=%v err=%v", bound, err)
	}
}
