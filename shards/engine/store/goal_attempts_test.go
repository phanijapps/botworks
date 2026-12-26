package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestGoalAttemptsPreserveTurnBoundariesAcrossRootReuse(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "attempts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal-one", SessionID: "research", ExecutionID: root, Role: "user", Content: "first"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.BeginGoalAttempt("research", root, goal.ID, "p", "m", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(id, "failed"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	second, err := s.Append(Message{ID: "goal-two", SessionID: "research", ExecutionID: root, Role: "user", Content: "second"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.LatestRecoverableAttempt("research")
	if err != nil || attempt == nil || attempt.ID != id || attempt.GoalMessageID != "goal-one" || attempt.EndSeq != goal.Seq {
		t.Fatalf("attempt boundary: %+v %v", attempt, err)
	}
	secondID, err := s.BeginGoalAttempt("research", root, second.ID, "p", "m", second.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(secondID, "completed"); err != nil {
		t.Fatal(err)
	}
	if attempt, err := s.LatestRecoverableAttempt("research"); err != nil || attempt != nil {
		t.Fatalf("stale failure: %+v %v", attempt, err)
	}
	if _, err := s.BuildSynthesisPacket(t.Context(), "research", id); !errors.Is(err, ErrSynthesisUnavailable) {
		t.Fatalf("stale packet: %v", err)
	}
	if err := s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if attempt, err := s.LatestRecoverableAttempt("research"); err != nil || attempt != nil {
		t.Fatalf("cleared attempt: %+v %v", attempt, err)
	}
}

func TestInterruptedGoalAttemptIsRecoveredOnDaemonRestart(t *testing.T) {
	old := daemonID
	t.Cleanup(func() { daemonID = old })
	SetDaemonID("before-restart")
	s, err := Open(filepath.Join(t.TempDir(), "attempt.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", true)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Append(Message{ID: "result", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "search", Content: "evidence"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDelegationView(result.ID, "approved evidence", true); err != nil {
		t.Fatal(err)
	}
	SetDaemonID("after-restart")
	if _, err := s.SweepOrphans("restart"); err != nil {
		t.Fatal(err)
	}
	packet, err := s.BuildSynthesisPacket(t.Context(), "s", id)
	if err != nil || len(packet.Evidence) != 1 || packet.Attempt.EndSeq != result.Seq {
		t.Fatalf("recovered packet: %+v %v", packet, err)
	}
}
