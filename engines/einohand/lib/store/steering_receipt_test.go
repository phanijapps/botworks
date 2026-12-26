package store

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestQueuedSteeringReceiptIsAtomicAndAnchored(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "original"})
	if err != nil {
		t.Fatal(err)
	}
	attempt := "att-1"
	if _, err := s.db.Exec(`INSERT INTO goal_attempts (id, session_id, execution_id, goal_message_id, provider, model, status, start_seq, created_at) VALUES (?, 's', ?, ?, 'p', 'm', 'running', ?, ?)`, attempt, root, goal.ID, goal.Seq, now()); err != nil {
		t.Fatal(err)
	}
	queued := domain.TimelineEvent{ID: "steer", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "queued", Text: "constraint"}}
	payload, err := json.Marshal(queued)
	if err != nil {
		t.Fatal(err)
	}
	event := Event{ID: "steer", SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}
	if err := s.AppendQueuedSteering(t.Context(), event, attempt); err != nil {
		t.Fatal(err)
	}
	var ordinal, anchor, rowID, count int64
	var gotAttempt, digest string
	err = s.db.QueryRow(`SELECT r.ordinal,r.anchor_seq,r.attempt_id,r.event_rowid,r.payload_digest,c.count FROM steering_receipts_v1 r JOIN steering_receipt_counters_v1 c ON c.session_id=r.session_id WHERE r.submission_id='steer'`).Scan(&ordinal, &anchor, &gotAttempt, &rowID, &digest, &count)
	if err != nil || ordinal != 1 || count != 1 || anchor != goal.Seq || gotAttempt != attempt || rowID <= 0 || len(digest) != 64 {
		t.Fatalf("receipt: ordinal=%d count=%d anchor=%d attempt=%q row=%d digest=%q err=%v", ordinal, count, anchor, gotAttempt, rowID, digest, err)
	}
	if err := s.AppendQueuedSteering(t.Context(), event, attempt); err == nil {
		t.Fatal("duplicate submission must fail atomically")
	}
	if err := s.db.QueryRow(`SELECT count FROM steering_receipt_counters_v1 WHERE session_id='s'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed insert changed counter: %d %v", count, err)
	}
	if _, err := s.db.Exec(`DELETE FROM timeline_events WHERE id='steer'`); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM steering_receipts_v1 WHERE submission_id='steer'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("receipt did not survive event removal: %d %v", count, err)
	}
	if err := s.ClearSession("s"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM steering_receipts_v1 WHERE session_id='s'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("clear left receipts: %d %v", count, err)
	}
}

func TestQueuedSteeringReceiptUsesExplicitRunAndRejectsChild(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	first := "att-first"
	if _, err := s.db.Exec(`INSERT INTO goal_attempts (id, session_id, execution_id, goal_message_id, provider, model, status, start_seq, created_at) VALUES (?, 's', ?, ?, 'p', 'm', 'running', ?, ?)`, first, root, goal.ID, goal.Seq, now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO goal_attempts (id, session_id, execution_id, goal_message_id, provider, model, status, start_seq, created_at) VALUES ('att-second', 's', ?, ?, 'p', 'm', 'running', ?, ?)`, root, goal.ID, goal.Seq, now()); err != nil {
		t.Fatal(err)
	}
	queued := domain.TimelineEvent{ID: "queued", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "queued", Status: "queued", Text: "constraint"}}
	payload, err := json.Marshal(queued)
	if err != nil {
		t.Fatal(err)
	}
	event := Event{ID: "queued", SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}
	if err := s.AppendQueuedSteering(t.Context(), event, "foreign-attempt"); err == nil {
		t.Fatal("foreign attempt was accepted")
	}
	if err := s.AppendQueuedSteering(t.Context(), event, first); err != nil {
		t.Fatal(err)
	}
	var recorded string
	if err := s.db.QueryRow(`SELECT attempt_id FROM steering_receipts_v1 WHERE submission_id='queued'`).Scan(&recorded); err != nil || recorded != first {
		t.Fatalf("wrong overlapping attempt: %q %v", recorded, err)
	}
	child, err := s.CreateChildExecution("s", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	queued.ID, queued.ExecutionID, queued.Steering.SubmissionID = "child", child, "child"
	payload, err = json.Marshal(queued)
	if err != nil {
		t.Fatal(err)
	}
	event.ID, event.ExecutionID, event.Payload = "child", child, string(payload)
	if err := s.AppendQueuedSteering(t.Context(), event, ""); err == nil {
		t.Fatal("child execution accepted steering receipt")
	}
}
