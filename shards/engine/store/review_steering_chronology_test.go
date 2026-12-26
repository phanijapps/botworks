package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func steeringEvent(eventID, root, submissionID, status, text string) Event {
	payload, err := json.Marshal(domain.TimelineEvent{ID: eventID, SessionID: "s", ExecutionID: root, Steering: &domain.SteeringEvent{SubmissionID: submissionID, Status: status, Text: text}})
	if err != nil {
		panic(err)
	}
	return Event{ID: eventID, SessionID: "s", ExecutionID: root, Kind: "agent_step", Payload: string(payload)}
}

// seedSteeredResearch builds a research session whose one instruction was
// accepted, written to the transcript, and then given the listed outcomes in
// order through the host's own receipt path.
func seedSteeredResearch(t *testing.T, outcomes ...string) (*Store, string, string) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimResearchIntent("s", "goal"); err != nil {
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
	if err = s.AppendQueuedSteering(t.Context(), steeringEvent("steer", root, "steer", "queued", "include this constraint"), attempt); err != nil {
		t.Fatal(err)
	}
	if err = s.AppendSteering(t.Context(), []Message{{ID: "steer", SessionID: "s", ExecutionID: root, Role: "user", Content: "include this constraint"}}); err != nil {
		t.Fatal(err)
	}
	for i, status := range outcomes {
		if err = s.AppendSteeringOutcome(t.Context(), steeringEvent(fmt.Sprintf("outcome-%d", i), root, "steer", status, "")); err != nil {
			t.Fatal(err)
		}
	}
	return s, root, attempt
}

func captureSteering(t *testing.T, s *Store, root, attempt string) ReviewSteering {
	t.Helper()
	snapshot, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt)
	if err != nil || len(snapshot.Steering) != 1 {
		t.Fatalf("steering snapshot: %+v %v", snapshot.Steering, err)
	}
	return snapshot.Steering[0]
}

// Every legitimate chronology reads back with its provenance: the in-flight
// record then a response, a legacy record that already meant a response, and
// a request that failed or was cancelled after dispatch.
func TestReviewSteeringChronologyAcceptsLegitimateShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		outcomes []string
		want     string
	}{
		{"dispatched then confirmed", []string{"dispatched", "confirmed"}, "confirmed"},
		{"legacy dispatched", []string{"dispatched"}, "dispatched"},
		{"cancelled in flight", []string{"dispatched", "unknown"}, "unknown"},
		{"undelivered", []string{"undelivered"}, "undelivered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := seedSteeredResearch(t, tc.outcomes...)
			got := captureSteering(t, s, root, attempt)
			if got.Status != tc.want || !got.StatusProven || !got.SubmissionProven || got.Text != "include this constraint" {
				t.Fatalf("chronology %v must read back as proven %s: %+v", tc.outcomes, tc.want, got)
			}
		})
	}
}

// Anything removed or rewritten out of a legitimate chronology refuses the
// review rather than being read as a complete one.
func TestReviewSteeringChronologyRefusesMissingOrAlteredRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, sql string }{
		{"terminal outcome deleted", `DELETE FROM timeline_events WHERE id='outcome-1'`},
		{"in-flight record altered", `UPDATE timeline_events SET payload=replace(payload,'"dispatched"','"confirmed"') WHERE id='outcome-0'`},
		{"queued event deleted", `DELETE FROM timeline_events WHERE id='steer'`},
		{"transcript row removed", `DELETE FROM messages WHERE id='steer'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := seedSteeredResearch(t, "dispatched", "confirmed")
			if _, err := s.db.Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			if _, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
				t.Fatalf("%s must refuse the review: %v", tc.name, err)
			}
		})
	}
}

// A second terminal outcome is never a legitimate chronology.
func TestReviewSteeringChronologyRefusesSecondTerminalOutcome(t *testing.T) {
	t.Parallel()
	s, root, attempt := seedSteeredResearch(t, "dispatched", "confirmed", "unknown")
	if _, err := s.CaptureReviewInstructions(t.Context(), "s", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("a second terminal outcome must refuse the review: %v", err)
	}
}

// A withdrawn receipt is not a gap in the chronology: the instruction still
// reads back, marked unproven. The engine, not the store, refuses to act on an
// unproven delivery (TestReviewSnapshotRejectsUnprovenSteeringDispatch).
func TestReviewSteeringChronologyMarksWithdrawnReceiptUnproven(t *testing.T) {
	t.Parallel()
	s, root, attempt := seedSteeredResearch(t, "dispatched", "confirmed")
	if _, err := s.db.Exec(`DELETE FROM steering_outcome_receipts_v1 WHERE submission_id='steer'`); err != nil {
		t.Fatal(err)
	}
	got := captureSteering(t, s, root, attempt)
	if got.Status != "confirmed" || got.StatusProven {
		t.Fatalf("withdrawn receipt must read as unproven, not vanish or pass: %+v", got)
	}
}
