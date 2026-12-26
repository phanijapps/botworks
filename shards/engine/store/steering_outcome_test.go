package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestSteeringOutcomeReceiptDetectsEventTampering(t *testing.T) {
	for _, mutation := range []string{"none", "changed", "deleted", "receipt removed"} {
		t.Run(mutation, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			root, err := s.EnsureSession("s", "research")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.ClaimResearchIntent("s", "goal"); err != nil {
				t.Fatal(err)
			}
			goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
			if err != nil {
				t.Fatal(err)
			}
			queued := domain.TimelineEvent{ID: "steer", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "queued", Text: "constraint"}}
			payload, err := json.Marshal(queued)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AppendQueuedSteering(t.Context(), Event{ID: "steer", SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}, attempt); err != nil {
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
			query := map[string]string{
				"changed":         `UPDATE timeline_events SET payload=replace(payload,'undelivered','dispatched') WHERE id='outcome'`,
				"deleted":         `DELETE FROM timeline_events WHERE id='outcome'`,
				"receipt removed": `DELETE FROM steering_outcome_receipts_v1 WHERE submission_id='steer'`,
			}[mutation]
			if query != "" {
				if _, err := s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
			if mutation == "changed" || mutation == "deleted" {
				if !errors.Is(err, ErrIncompleteGoalEvidence) {
					t.Fatalf("tampered outcome accepted: %v", err)
				}
				return
			}
			if err != nil || len(snapshot.Steering) != 1 || snapshot.Steering[0].StatusProven != (mutation == "none") {
				t.Fatalf("outcome proof: %+v %v", snapshot, err)
			}
		})
	}
}
