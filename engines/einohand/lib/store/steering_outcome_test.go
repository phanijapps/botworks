package store

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestSteeringOutcomeReceiptIsAtomicAndRejectsDuplicates(t *testing.T) {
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
	if _, err := s.db.Exec(`INSERT INTO goal_attempts (id, session_id, execution_id, goal_message_id, provider, model, status, start_seq, created_at) VALUES ('att-1', 's', ?, ?, 'p', 'm', 'running', ?, ?)`, root, goal.ID, goal.Seq, now()); err != nil {
		t.Fatal(err)
	}
	queued := domain.TimelineEvent{ID: "steer", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "queued", Text: "constraint"}}
	payload, err := json.Marshal(queued)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendQueuedSteering(t.Context(), Event{ID: "steer", SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}, "att-1"); err != nil {
		t.Fatal(err)
	}
	outcome := domain.TimelineEvent{ID: "outcome", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "undelivered"}}
	payload, err = json.Marshal(outcome)
	if err != nil {
		t.Fatal(err)
	}
	event := Event{ID: "outcome", SessionID: "s", ExecutionID: root, Kind: "session", Payload: string(payload)}
	if err := s.AppendSteeringOutcome(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendSteeringOutcome(t.Context(), event); err == nil {
		t.Fatal("duplicate outcome accepted")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM steering_outcome_receipts_v1 WHERE submission_id='steer'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected 1 outcome receipt, got %d (%v)", count, err)
	}
}
