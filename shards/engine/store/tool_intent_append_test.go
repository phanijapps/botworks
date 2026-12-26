package store

import "testing"

func TestAppendToolIntentRejectsLateRootAndChild(t *testing.T) {
	t.Parallel()
	s, root, first := rootMCPFixture(t)
	child, err := s.CreateAuditedChildExecution("research", root, "worker", root, first.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	intent := func(id, execution, agent string) Message {
		return Message{ID: id, SessionID: "research", ExecutionID: execution, Agent: agent, Role: "assistant", ToolCalls: `[{"id":"call","function":{"name":"echo","arguments":"{}"}}]`}
	}
	if _, err = s.AppendToolIntent(intent("first-intent", root, "root"), first.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendToolIntent(intent("child-intent", child, "worker"), first.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendToolIntent(intent("forged-agent", child, "other"), first.AttemptID); err == nil {
		t.Fatal("accepted a forged child agent")
	}
	if err = s.FinishGoalAttempt(first.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "next-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendToolIntent(intent("late-root", root, "root"), first.AttemptID); err == nil {
		t.Fatal("accepted late root intent")
	}
	if _, err = s.AppendToolIntent(intent("late-child", child, "worker"), first.AttemptID); err == nil {
		t.Fatal("accepted late child intent")
	}
	if _, err = s.AppendToolIntent(intent("wrong-owner", child, "worker"), second); err == nil {
		t.Fatal("adopted earlier child into new attempt")
	}
	if _, err = s.AppendToolIntent(intent("second-intent", root, "root"), second); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"late-root", "late-child", "wrong-owner", "forged-agent"} {
		var count int
		if err = s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id=?`, id).Scan(&count); err != nil || count != 0 {
			t.Fatalf("rejected intent %s persisted: %d %v", id, count, err)
		}
	}
	if got, err := s.SnapshotToolIntents(t.Context(), "research", second); err != nil || len(got) != 1 || got[0].MessageID != "second-intent" {
		t.Fatalf("new audit: %+v %v", got, err)
	}
}

func TestAppendToolIntentRollsBackWithoutReceipt(t *testing.T) {
	t.Parallel()
	s, root, attempt := rootMCPFixture(t)
	if _, err := s.db.Exec(`DROP TRIGGER record_tool_intent_v2`); err != nil {
		t.Fatal(err)
	}
	_, err := s.AppendToolIntent(Message{ID: "unrecorded", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"call"}]`}, attempt.AttemptID)
	if err == nil {
		t.Fatal("accepted intent without a receipt")
	}
	var count int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id='unrecorded'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unrecorded intent persisted: %d %v", count, err)
	}
}

func TestIntentOnlyChildDoesNotClaimSourceAudit(t *testing.T) {
	t.Parallel()
	s, root, attempt := rootMCPFixture(t)
	child, err := s.CreateIntentAuditedChildExecution("research", root, "worker", root, attempt.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendToolIntent(Message{ID: "child-intent", SessionID: "research", ExecutionID: child, Agent: "worker", Role: "assistant", ToolCalls: `[{"id":"call","function":{"name":"mcp_search","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
		t.Fatal(err)
	}
	var intent, source int
	err = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM tool_intent_children_v1 WHERE execution_id=?),(SELECT COUNT(*) FROM guarded_child_mcp_audits_v1 WHERE execution_id=?)+(SELECT COUNT(*) FROM guarded_child_native_audits_v1 WHERE execution_id=?)+(SELECT COUNT(*) FROM guarded_child_control_audits_v1 WHERE execution_id=?)`, child, child, child, child).Scan(&intent, &source)
	if err != nil || intent != 1 || source != 0 {
		t.Fatalf("intent/source markers: %d/%d %v", intent, source, err)
	}
	if _, err = s.SnapshotToolIntents(t.Context(), "research", attempt.AttemptID); err != nil {
		t.Fatalf("intent identity unavailable: %v", err)
	}
	if _, err = s.CreateAuditedChildExecution("research", child, "nested", root, attempt.AttemptID); err == nil {
		t.Fatal("intent-only parent granted a source-audited child")
	}
	if _, err = s.Append(Message{ID: "child-source", SessionID: "research", ExecutionID: child, Agent: "worker", Role: "tool", ToolName: "mcp_search", ToolCallID: "call", Content: "private source"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "derived", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", Content: "derived answer"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id IN ('child-intent','child-source')`); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishGoalAttempt(attempt.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	path := s.Path()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	snapshot, err := reopened.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 10000)
	if err != nil || !snapshot.ChildMCPCoverage.Unmarked || !snapshot.ChildNativeCoverage.Unmarked || !snapshot.ChildControlCoverage.Unmarked {
		t.Fatalf("deleted source falsely gained coverage: %+v %v", snapshot, err)
	}
}
