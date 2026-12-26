package einohand

import (
	"context"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/store"
)

func TestSubmissionResultExcludesToolProgressAndBlankAnswer(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "goal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	const session, run = "session", "attempt"
	if err := db.EnsureSessionShell(session, "research"); err != nil {
		t.Fatal(err)
	}
	ctx := store.WithGoalSubmission(t.Context(), store.GoalSubmissionInput{ID: "request", Digest: "digest"})
	root, err := db.AdmitGoalRoot(ctx, session, run, false)
	if err != nil {
		t.Fatal(err)
	}
	e := New(Deps{Store: db})
	scope := runScope{sessionID: session, execID: root, submissionRunID: run}
	if _, err := e.appendAssistant(context.Background(), scope, "I'll look into it", `[{"id":"tool-1"}]`, "", "fake", "model", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.appendAssistant(context.Background(), scope, "  ", "", "", "fake", "model", nil); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishSubmittedExecution(t.Context(), root, run, "completed", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	receipt, err := db.ReadGoalSubmission(session, "request")
	if err != nil || receipt == nil || receipt.Status != "completed" || receipt.ResultMessageID != "" {
		t.Fatalf("progress became a final result: %+v (%v)", receipt, err)
	}
}
