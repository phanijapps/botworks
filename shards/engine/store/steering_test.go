package store

import (
	"path/filepath"
	"testing"
)

func TestAppendSteeringBatchIsAtomicAndOrdered(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	root, err := s.EnsureSession("steering", "research")
	if err != nil {
		t.Fatal(err)
	}
	batch := []Message{
		{ID: "first", SessionID: "steering", ExecutionID: root, Role: "user", Content: "first instruction"},
		{ID: "first", SessionID: "steering", ExecutionID: root, Role: "user", Content: "second instruction"},
	}
	if err := s.AppendSteering(t.Context(), batch); err == nil {
		t.Fatal("duplicate row must roll back the entire batch")
	}
	rows, err := s.Replay("steering", 0, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("failed batch left rows: %+v, %v", rows, err)
	}
	batch[1].ID = "second"
	if err := s.AppendSteering(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Replay("steering", 0, 10)
	if err != nil || len(rows) != 2 || rows[0].Content != batch[0].Content || rows[1].Content != batch[1].Content || rows[0].Seq >= rows[1].Seq {
		t.Fatalf("steering order: %+v, %v", rows, err)
	}
}
