package store

import "testing"

func TestChildMCPAuditBindsRootAttemptAndAncestry(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	first, err := s.CreateAuditedChildExecution("research", root, "researcher", root, ref.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	nested, err := s.CreateAuditedChildExecution("research", first, "checker", root, ref.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	var parent, attempt, storedRoot string
	if err = s.db.QueryRow(`SELECT parent_id,attempt_id,root_execution_id FROM guarded_child_mcp_audits_v1 WHERE execution_id=?`, nested).Scan(&parent, &attempt, &storedRoot); err != nil || parent != first || attempt != ref.AttemptID || storedRoot != root {
		t.Fatalf("wrong audit chain: %q %q %q %v", parent, attempt, storedRoot, err)
	}
	older, err := s.CreateGuardedChildExecution("research", root, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateAuditedChildExecution("research", older, "checker", root, ref.AttemptID); err == nil {
		t.Fatal("feed-only parent was promoted to MCP audit")
	}
	if _, err = s.CreateAuditedChildExecution("other", root, "checker", root, ref.AttemptID); err == nil {
		t.Fatal("cross-session child accepted")
	}
	if _, err = s.CreateAuditedChildExecution("research", root, "checker", root, "missing"); err == nil {
		t.Fatal("unknown attempt accepted")
	}
}

func TestChildMCPAuditRollsBackAndRejectsConcurrentAttempt(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_child_mcp_audit BEFORE INSERT ON guarded_child_mcp_audits_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAuditedChildExecution("research", root, "researcher", root, ref.AttemptID); err == nil {
		t.Fatal("child created without MCP marker")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM executions WHERE session_id='research' AND parent_id IS NOT NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial child creation: %d %v", count, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_child_mcp_audit`); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "concurrent", SessionID: "research", ExecutionID: root, Role: "user", Content: "second"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateAuditedChildExecution("research", root, "researcher", root, ref.AttemptID); err == nil {
		t.Fatal("overlapping attempt admitted")
	}
}

func TestChildMCPAuditRejectsFinishedNewerAttempt(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	goal, err := s.Append(Message{ID: "newer-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "newer"})
	if err != nil {
		t.Fatal(err)
	}
	newer, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishGoalAttempt(newer, "completed"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateAuditedChildExecution("research", root, "researcher", root, ref.AttemptID); err == nil {
		t.Fatal("old attempt created child after newer attempt finished")
	}
}
