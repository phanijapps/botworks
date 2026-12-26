package store

import "testing"

func TestGoalSubmissionKeepsOutcomeAcrossLaterRunAndRestart(t *testing.T) {
	s := openMem(t)
	t.Cleanup(func() { SetDaemonID("") })
	SetDaemonID("before-restart")
	const session = "recoverable-goal"
	if err := s.EnsureSessionShell(session, "research"); err != nil {
		t.Fatal(err)
	}
	start := func(id, run, message string) string {
		t.Helper()
		ctx := WithGoalSubmission(t.Context(), GoalSubmissionInput{ID: id, Digest: "digest"})
		root, err := s.AdmitGoalRoot(ctx, session, run, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.AppendSubmissionAnswer(run, Message{ID: message, SessionID: session, ExecutionID: root, Role: "assistant", Content: message}); err != nil {
			t.Fatal(err)
		}
		return root
	}
	check := func(id, run, status, result string) {
		t.Helper()
		r, err := s.ReadGoalSubmission(session, id)
		if err != nil || r == nil || r.RunID != run || r.Status != status || r.ResultText != result {
			t.Fatalf("receipt %s: %+v, %v", id, r, err)
		}
	}
	root := start("first", "run-1", "answer-1")
	if err := s.FinishSubmittedExecution(t.Context(), root, "run-1", "completed", "", 1, 1); err != nil {
		t.Fatal(err)
	}
	start("second", "run-2", "partial-2")
	check("first", "run-1", "completed", "answer-1")
	start("third", "run-3", "partial-3")
	check("second", "run-2", "interrupted", "partial-2")
	SetDaemonID("after-restart")
	if _, err := s.SweepOrphans("interrupted by restart"); err != nil {
		t.Fatal(err)
	}
	check("second", "run-2", "interrupted", "partial-2")
	check("third", "run-3", "interrupted", "partial-3")
	check("first", "run-1", "completed", "answer-1")
	if err := s.DeleteWardSession(session); err != nil {
		t.Fatal(err)
	}
	if receipt, err := s.ReadGoalSubmission(session, "first"); err != nil || receipt != nil {
		t.Fatalf("deleted session retained a receipt: %+v, %v", receipt, err)
	}
}
