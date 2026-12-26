package store

import (
	"encoding/json"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestWardReadAdmissionRequiresEveryHistoricalRecipient(t *testing.T) {
	t.Parallel()
	s, root, child := childMCPFixture(t)
	if _, err := s.db.Exec(`DELETE FROM messages WHERE id='child-mcp'`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionWard("research", "notes"); err != nil {
		t.Fatal(err)
	}
	args := `{"path":"source.md"}`
	calls, err := json.Marshal([]map[string]any{{"id": "ward-call", "function": map[string]string{"name": "read", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "ward-intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: string(calls)}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "ward-result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "read", ToolCallID: "ward-call"}); err != nil {
		t.Fatal(err)
	}
	identity := domain.WardSourceIdentity{Ward: "notes", Token: strings.Repeat("a", 64), Policy: strings.Repeat("b", 64)}
	ref := WardReadHistoryReference{MessageID: "ward-result", SessionID: "research", RootID: root, ExecutionID: root, Agent: "root", AttemptID: child.AttemptID, Ward: identity}
	guard := func(prepare, commit func() error) error {
		if err := prepare(); err != nil {
			return err
		}
		return commit()
	}
	saved, err := s.SaveWardReadHistory(t.Context(), ref, args, "approved", guard)
	if err != nil {
		t.Fatal(err)
	}
	var oldStart int64
	if err = s.db.QueryRow(`SELECT start_seq FROM goal_attempts WHERE id=?`, child.AttemptID).Scan(&oldStart); err != nil {
		t.Fatal(err)
	}
	late, err := s.CreateAuditedChildExecution("research", root, "late-child", root, child.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishGoalAttempt(child.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "followup", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	first := ChildMCPRecipient{AttemptID: child.AttemptID, AttemptStart: oldStart, Origins: []FeedOriginActor{{ExecutionID: child.ExecutionID, ParentID: root, Agent: child.Agent, Depth: 1}}}
	second := ChildMCPRecipient{AttemptID: child.AttemptID, AttemptStart: oldStart, Origins: []FeedOriginActor{{ExecutionID: late, ParentID: root, Agent: "late-child", Depth: 1}}}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}
	bound := false
	admit := func(recipients []ChildMCPRecipient) error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{WardReads: []WardReadHistoryReference{saved}, VerifyWardReadRecipients: true}, recipients, false, next, readers, nil, func() error { bound = true; return nil })
	}
	if err = admit([]ChildMCPRecipient{first}); err == nil || bound {
		t.Fatal("missing historical recipient reached admission")
	}
	if err = admit([]ChildMCPRecipient{first, second}); err != nil || !bound {
		t.Fatalf("complete recipient set rejected: %v", err)
	}
	later, err := s.CreateAuditedChildExecution("research", root, "later-child", root, next)
	if err != nil {
		t.Fatal(err)
	}
	previous := next
	if err = s.FinishGoalAttempt(previous, "completed"); err != nil {
		t.Fatal(err)
	}
	thirdGoal, err := s.Append(Message{ID: "third-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue again"})
	if err != nil {
		t.Fatal(err)
	}
	next, err = s.BeginGoalAttempt("research", root, thirdGoal.ID, "test", "test", thirdGoal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	third := ChildMCPRecipient{AttemptID: previous, AttemptStart: goal.Seq, Origins: []FeedOriginActor{{ExecutionID: later, ParentID: root, Agent: "later-child", Depth: 1}}}
	bound = false
	if err = admit([]ChildMCPRecipient{first, second}); err == nil || bound {
		t.Fatal("missing later-attempt recipient reached admission")
	}
	if err = admit([]ChildMCPRecipient{first, second, third}); err != nil || !bound {
		t.Fatalf("complete later-attempt recipients rejected: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_mcp_audits_v1 SET agent='changed' WHERE execution_id=?`, late); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit([]ChildMCPRecipient{first}); err == nil || bound {
		t.Fatal("changed omitted recipient audit escaped admission")
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_mcp_audits_v1 SET agent='late-child' WHERE execution_id=?`, late); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateGuardedChildExecution("research", root, "unmarked-child"); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit([]ChildMCPRecipient{first, second, third}); err == nil || bound {
		t.Fatal("new unmarked child escaped recipient coverage")
	}
}
