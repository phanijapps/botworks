package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestReviewSteeringReceiptsDetectMissingAndAlteredOccurrences(t *testing.T) {
	for _, mutation := range []string{"none", "event deleted", "event changed", "receipt deleted", "counter deleted", "anchor deleted", "anchor replaced", "unanchored"} {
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
			anchor, err := s.Append(Message{ID: "anchor", SessionID: "s", ExecutionID: root, Role: "assistant", Content: "work"})
			if err != nil {
				t.Fatal(err)
			}
			event := domain.TimelineEvent{ID: "steer", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "queued", Text: "constraint"}}
			payload, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			owner := attempt
			if mutation == "unanchored" {
				owner = ""
			}
			if err := s.AppendQueuedSteering(t.Context(), Event{ID: event.ID, SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}, owner); err != nil {
				t.Fatal(err)
			}
			query := map[string]string{
				"event deleted":   `DELETE FROM timeline_events WHERE id='steer'`,
				"event changed":   `UPDATE timeline_events SET payload=replace(payload,'constraint','changed') WHERE id='steer'`,
				"receipt deleted": `DELETE FROM steering_receipts_v1 WHERE submission_id='steer'`,
				"counter deleted": `DELETE FROM steering_receipt_counters_v1 WHERE session_id='s'`,
				"anchor deleted":  `DELETE FROM messages WHERE id='anchor'`,
				"anchor replaced": `DELETE FROM messages WHERE id='anchor'`,
			}[mutation]
			if query != "" {
				if _, err := s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if mutation == "anchor replaced" {
				if _, err := s.Append(Message{ID: "replacement", SessionID: "s", ExecutionID: root, Role: "assistant", Content: "other"}); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
			if mutation != "none" && mutation != "unanchored" {
				if !errors.Is(err, ErrIncompleteGoalEvidence) {
					t.Fatalf("tampering not detected: %v", err)
				}
				return
			}
			if err != nil || len(snapshot.Steering) != 1 {
				t.Fatalf("snapshot=%+v err=%v", snapshot, err)
			}
			item := snapshot.Steering[0]
			if item.AnchorSeq != anchor.Seq || item.Ordinal != 1 || item.SubmissionProven != (mutation == "none") {
				t.Fatalf("incorrect receipt attribution: %+v", item)
			}
		})
	}
}

func TestSteeringReceiptAnchorMigrationLeavesOldReceiptUnproven(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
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
	event := domain.TimelineEvent{ID: "steer", SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: "steer", Status: "queued", Text: "constraint"}}
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendQueuedSteering(t.Context(), Event{ID: "steer", SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}, attempt); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE steering_receipts_v1 DROP COLUMN anchor_id`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	snapshot, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
	if err != nil || len(snapshot.Steering) != 1 || snapshot.Steering[0].SubmissionProven || snapshot.Steering[0].StatusProven {
		t.Fatalf("old receipt must stay unproven: %+v %v", snapshot, err)
	}
}
