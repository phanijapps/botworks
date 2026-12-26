package store

import "testing"

func TestCommitSynthesisRollsBackOnTerminalWriteFailure(t *testing.T) {
	s, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateChildExecution("s", root, "synthesis-retry")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_synthesis BEFORE UPDATE ON executions WHEN NEW.status = 'partial' BEGIN SELECT RAISE(ABORT, 'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	message := Message{ID: "answer", SessionID: "s", ExecutionID: id, Role: "assistant", Agent: "root", Content: "answer"}
	event := Event{ID: "done", SessionID: "s", ExecutionID: id, Kind: "session", Payload: "{}"}
	if err := s.CommitSynthesis(message, event, 3, 4); err == nil {
		t.Fatal("expected write failure")
	}
	rows, err := s.Replay("s", 0, 100)
	if err != nil || len(rows) != 0 {
		t.Fatalf("partial commit: %v, %v", rows, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_synthesis`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_event BEFORE INSERT ON timeline_events WHEN NEW.id = 'done' BEGIN SELECT RAISE(ABORT, 'injected event failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.CommitSynthesis(message, event, 3, 4); err == nil {
		t.Fatal("expected event write failure")
	}
	rows, err = s.Replay("s", 0, 100)
	if err != nil || len(rows) != 0 {
		t.Fatalf("event failure left answer: %v, %v", rows, err)
	}
	_, _, status, err := s.ExecutionUsage(id)
	if err != nil || status != "running" {
		t.Fatalf("event failure left terminal status: %s, %v", status, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_event`); err != nil {
		t.Fatal(err)
	}
	if err := s.CommitSynthesis(message, event, 3, 4); err != nil {
		t.Fatal(err)
	}
	in, out, status, err := s.ExecutionUsage(id)
	if err != nil || in != 3 || out != 4 || status != "partial" {
		t.Fatalf("status %s %d %d: %v", status, in, out, err)
	}
	rows, err = s.Replay("s", 0, 100)
	if err != nil || len(rows) != 1 || rows[0].Content != "answer" {
		t.Fatalf("answer missing: %v, %v", rows, err)
	}
}
