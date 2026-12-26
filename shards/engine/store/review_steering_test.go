package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestReviewSnapshotRetainsQueuedSteeringAndRechecksOutcomes(t *testing.T) {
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
	appendSteeringReviewEvent(t, s, root, "steer", "steer", "queued", "include this constraint")
	snapshot, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
	if err != nil || len(snapshot.Steering) != 1 || snapshot.Steering[0].Text != "include this constraint" || snapshot.Steering[0].Status != "queued" {
		t.Fatalf("queued instruction lost: %+v, %v", snapshot, err)
	}
	appendSteeringReviewEvent(t, s, root, "outcome", "steer", "undelivered", "")
	if err := validateReviewInstructionSnapshot(t.Context(), s.db, "s", root, attempt, snapshot); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("changed steering outcome must invalidate review: %v", err)
	}
	updated, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
	if err != nil || updated.Steering[0].Status != "undelivered" {
		t.Fatalf("undelivered instruction lost: %+v, %v", updated, err)
	}
}

func TestReviewSnapshotRejectsUnprovenSteeringDispatch(t *testing.T) {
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
	appendSteeringReviewEvent(t, s, root, "steer", "steer", "queued", "original text")
	appendSteeringReviewEvent(t, s, root, "outcome", "steer", "dispatched", "")
	if _, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("dispatch without matching transcript accepted: %v", err)
	}
	if _, err := s.Append(Message{ID: "steer", SessionID: "s", ExecutionID: root, Role: "user", Content: "original text"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
	if err != nil || len(snapshot.Steering) != 1 || snapshot.Steering[0].Status != "dispatched" {
		t.Fatalf("matching dispatch rejected: %+v, %v", snapshot, err)
	}
}

func appendSteeringReviewEvent(t *testing.T, s *Store, root, eventID, submissionID, status, text string) {
	t.Helper()
	payload, err := json.Marshal(domain.TimelineEvent{ID: eventID, Steering: &domain.SteeringEvent{SubmissionID: submissionID, Status: status, Text: text}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(Event{ID: eventID, SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
}
