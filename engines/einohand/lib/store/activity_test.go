package store

import (
	"context"
	"testing"
	"time"
)

// The dream's idle gate asks two things of the store: how many executions are
// running, and when the newest message was written. A fresh store has none.
func TestActivityReadsRunningAndLastMessage(t *testing.T) {
	s, err := Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	a, err := s.Activity(ctx)
	if err != nil || a.Running != 0 || !a.NoMessages {
		t.Fatalf("fresh: %+v %v", a, err)
	}
	root, err := s.EnsureSession("s1", "chat") // the root execution is born running
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.Activity(ctx)
	if err != nil || a.Running != 1 || !a.NoMessages {
		t.Fatalf("a run in progress, no message yet: %+v %v", a, err)
	}
	if _, err := s.Append(Message{SessionID: "s1", ExecutionID: root, Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	a, err = s.Activity(ctx)
	if err != nil || a.Running != 1 || a.NoMessages || time.Since(a.LastMessageAt) > time.Minute {
		t.Fatalf("a message written: %+v %v", a, err)
	}
	if err := s.FinishExecution(root, "completed", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	a, err = s.Activity(ctx)
	if err != nil || a.Running != 0 || a.NoMessages {
		t.Fatalf("the run finished: %+v %v", a, err)
	}
}
