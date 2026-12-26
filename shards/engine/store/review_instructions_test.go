package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewInstructionSnapshotPreservesAndRechecksFollowups(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimResearchIntent("research", "Original goal with exact constraints"); err != nil {
		t.Fatal(err)
	}
	for _, item := range []Message{
		{ID: "original", SessionID: "research", ExecutionID: root, Role: "user", Content: "Original goal with exact constraints"},
		{ID: "prior-steer", SessionID: "research", ExecutionID: root, Role: "user", Content: "Include the earlier revision"},
	} {
		if _, err := s.Append(item); err != nil {
			t.Fatal(err)
		}
	}
	goal, err := s.Append(Message{ID: "followup", SessionID: "research", ExecutionID: root, Role: "user", Content: "Now investigate the exception"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.CaptureReviewInstructions(t.Context(), "research", root, attempt)
	if err != nil || snapshot.OriginalGoal != "Original goal with exact constraints" || len(snapshot.Messages) != 3 || snapshot.Messages[1].Text != "Include the earlier revision" || !snapshot.Messages[2].Current {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
	if err := validateReviewInstructionSnapshot(t.Context(), s.db, "research", root, attempt, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "new-steer", SessionID: "research", ExecutionID: root, Role: "user", Content: "Do not ignore this"}); err != nil {
		t.Fatal(err)
	}
	if err := validateReviewInstructionSnapshot(t.Context(), s.db, "research", root, attempt, snapshot); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("new instruction must invalidate review: %v", err)
	}
	if _, err := s.CaptureReviewInstructions(t.Context(), "other", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("foreign session: %v", err)
	}
}

func TestReviewInstructionSnapshotRefusesOversizedOrInvalidText(t *testing.T) {
	for _, value := range []string{strings.Repeat("x", reviewInstructionMaxBytes), string([]byte{0xff})} {
		t.Run(fmtInstructionCase(value), func(t *testing.T) {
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
			goal, err := s.Append(Message{ID: "g", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Append(Message{ID: "extra", SessionID: "s", ExecutionID: root, Role: "user", Content: value}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
				t.Fatalf("invalid instruction was accepted: %v", err)
			}
		})
	}
}

func fmtInstructionCase(value string) string {
	if len(value) == 1 {
		return "invalid utf8"
	}
	return "oversized"
}

func TestReviewInstructionSnapshotRejectsOversizedGoalIDAndChildExecution(t *testing.T) {
	for _, child := range []bool{false, true} {
		t.Run(fmtInstructionExecution(child), func(t *testing.T) {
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
			execution, id := root, strings.Repeat("i", 513)
			if child {
				execution, err = s.CreateChildExecution("s", root, "worker")
				if err != nil {
					t.Fatal(err)
				}
				id = "child-goal"
			}
			goal, err := s.Append(Message{ID: id, SessionID: "s", ExecutionID: execution, Role: "user", Content: "goal"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := s.BeginGoalAttempt("s", execution, goal.ID, "p", "m", goal.Seq, "fp", false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.CaptureReviewInstructions(t.Context(), "s", execution, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
				t.Fatalf("untrusted execution or oversized ID accepted: %v", err)
			}
		})
	}
}

func fmtInstructionExecution(child bool) string {
	if child {
		return "child execution"
	}
	return "oversized ID"
}
