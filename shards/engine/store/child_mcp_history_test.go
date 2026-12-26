package store

import (
	"strings"
	"testing"

	"zbot/zh/domain"
)

func childMCPFixture(t *testing.T) (*Store, string, MCPHistoryReference) {
	t.Helper()
	s, root, parent := rootMCPFixture(t)
	child, err := s.CreateAuditedChildExecution("research", root, "researcher", root, parent.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "child-mcp", SessionID: "research", ExecutionID: child, Role: "tool", Agent: "researcher", ToolName: "mcp_web_search", Content: "private child source"}); err != nil {
		t.Fatal(err)
	}
	return s, root, MCPHistoryReference{MessageID: "child-mcp", SessionID: "research", ExecutionID: child, Agent: "researcher", SourceNamed: true, AttemptID: parent.AttemptID, Server: "web", Tool: "search", ExternalName: "mcp_web_search", Generation: strings.Repeat("b", 64)}
}

func TestChildMCPHistoryCommitsWithBoundAudit(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	saved, err := s.SaveChildMCPHistory(t.Context(), root, ref, "approved child source")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Seq <= 0 || saved.RowID <= 0 || saved.Digest == "" {
		t.Fatalf("missing projection identity: %+v", saved)
	}
	var storedRoot, attempt string
	if err = s.db.QueryRow(`SELECT root_execution_id,attempt_id FROM guarded_child_mcp_history_v1 WHERE message_id=?`, ref.MessageID).Scan(&storedRoot, &attempt); err != nil || storedRoot != root || attempt != ref.AttemptID {
		t.Fatalf("wrong source binding: %q %q %v", storedRoot, attempt, err)
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id=?`, ref.MessageID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM guarded_child_mcp_history_v1 WHERE message_id=?`, ref.MessageID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("source tombstone lost: %d %v", count, err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM guarded_child_mcp_history_v1 WHERE session_id='research'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("clear retained source: %d %v", count, err)
	}
}

func TestChildMCPHistoryRejectsForgedAuditAndRollsBack(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	forged := ref
	forged.AttemptID = "other"
	if _, err := s.SaveChildMCPHistory(t.Context(), root, forged, "private"); err == nil {
		t.Fatal("forged attempt accepted")
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_child_mcp_source BEFORE INSERT ON guarded_child_mcp_history_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveChildMCPHistory(t.Context(), root, ref, "private"); err == nil {
		t.Fatal("failed child source tombstone accepted")
	}
	if _, found, err := s.DelegationView(ref.MessageID); err != nil || found {
		t.Fatalf("partial child projection: %t %v", found, err)
	}
}

func TestChildMCPHistoryRejectsNewerAttemptAfterAuditRow(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	goal, err := s.Append(Message{ID: "newer-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "newer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveChildMCPHistory(t.Context(), root, ref, "late private source"); err == nil {
		t.Fatal("late child source was accepted after newer goal")
	}
	if _, found, err := s.DelegationView(ref.MessageID); err != nil || found {
		t.Fatalf("late projection persisted: %t %v", found, err)
	}
}

func TestChildMCPAdmissionRechecksProjectionAndChain(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	saved, err := s.SaveChildMCPHistory(t.Context(), root, ref, "approved child source")
	if err != nil {
		t.Fatal(err)
	}
	child := ChildMCPHistoryReference{Reference: saved, RootExecutionID: root, Origins: []FeedOriginActor{{ExecutionID: ref.ExecutionID, ParentID: root, Agent: ref.Agent, Depth: 1}}}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	if err = s.WithAllSourceHistoryAdmission(t.Context(), nil, nil, []ChildMCPHistoryReference{child}, nil, false, ref.AttemptID, readers, nil, func() error { bound = true; return nil }); err != nil || !bound {
		t.Fatalf("source not admitted: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_mcp_audits_v1 SET parent_id='wrong' WHERE execution_id=?`, ref.ExecutionID); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = s.WithAllSourceHistoryAdmission(t.Context(), nil, nil, []ChildMCPHistoryReference{child}, nil, false, ref.AttemptID, readers, nil, func() error { bound = true; return nil }); err == nil || bound {
		t.Fatalf("changed chain admitted: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_mcp_audits_v1 SET parent_id=? WHERE execution_id=?`, root, ref.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='approved child sourcE' WHERE message_id=?`, ref.MessageID); err != nil {
		t.Fatal(err)
	}
	if err = s.WithAllSourceHistoryAdmission(t.Context(), nil, nil, []ChildMCPHistoryReference{child}, nil, false, ref.AttemptID, readers, nil, func() error { return nil }); err == nil {
		t.Fatal("changed child projection admitted")
	}
}

func TestChildMCPHistorySnapshotRestoresAndDetectsTampering(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	saved, err := s.SaveChildMCPHistory(t.Context(), root, ref, "approved child source")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || len(snap.ChildMCPSources) != 1 {
		t.Fatalf("missing source snapshot: %+v %v", snap.ChildMCPSources, err)
	}
	item := snap.ChildMCPSources[0]
	if item.Reference != saved || item.RootExecutionID != root || len(item.Origins) != 1 || item.Origins[0].ExecutionID != ref.ExecutionID || item.Origins[0].ParentID != root || item.Origins[0].Agent != ref.Agent || item.Origins[0].Depth != 1 {
		t.Fatalf("wrong source chain: %+v", item)
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='approved child sourcE' WHERE message_id=?`, ref.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("same-size child source change escaped snapshot")
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id=?`, ref.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("deleted child source escaped tombstone")
	}
}

func TestChildMCPAuditSnapshotRejectsOversizedIdentity(t *testing.T) {
	t.Parallel()
	s, root, ref := childMCPFixture(t)
	if _, err := s.db.Exec(`UPDATE guarded_child_mcp_audits_v1 SET agent=? WHERE execution_id=?`, strings.Repeat("x", 2*1024*1024), ref.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("oversized child audit identity was accepted")
	}
}
