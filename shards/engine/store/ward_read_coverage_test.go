package store

import (
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestWardReadCoverageRechecksEmptySnapshotUnderLease(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	if _, err := s.Append(Message{ID: "prior-tool", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "other", Content: "prior"}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(ref.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "followup", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	bound := false
	admit := func() error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{VerifyWardReads: true}, nil, false, attempt, []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}, nil, func() error { bound = true; return nil })
	}
	if err = admit(); err != nil || !bound {
		t.Fatalf("empty coverage rejected: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE messages SET tool_name='read' WHERE id='prior-tool'`); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("new unrecorded historical read reached admission")
	}
}

func TestWardReadCoverageRejectsOversizedMessageIdentity(t *testing.T) {
	t.Parallel()
	s, root, _ := rootMCPFixture(t)
	if _, err := s.Append(Message{ID: strings.Repeat("x", 513), SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := firstUnrecordedWardRead(t.Context(), s.db, "research", root, 1<<63-1, nil); err == nil {
		t.Fatal("oversized message identity accepted")
	}
}
