package store

import (
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func rootMCPFixture(t *testing.T) (*Store, string, MCPHistoryReference) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "original"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Append(Message{ID: "mcp-result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "mcp_web_search", Content: "raw private source"})
	if err != nil {
		t.Fatal(err)
	}
	ref := MCPHistoryReference{MessageID: "mcp-result", SessionID: "research", ExecutionID: root, Agent: "root", AttemptID: attempt, Server: "web", Tool: "search", ExternalName: "mcp_web_search", Generation: strings.Repeat("a", 64)}
	return s, root, ref
}

func TestRootMCPHistoryAtomicSnapshotAndAdmission(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	saved, err := s.SaveRootMCPHistory(t.Context(), ref, "approved source")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || len(snap.MCPSources) != 1 || snap.MCPSources[0] != saved {
		t.Fatalf("snapshot: %+v %v", snap.MCPSources, err)
	}
	reader := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	if err = s.WithSourceHistoryAdmission(t.Context(), nil, []MCPHistoryReference{saved}, ref.AttemptID, reader, nil, func() error { bound = true; return nil }); err != nil || !bound {
		t.Fatalf("source not admitted: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='approved sourcE' WHERE message_id='mcp-result'`); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = s.WithSourceHistoryAdmission(t.Context(), nil, []MCPHistoryReference{saved}, ref.AttemptID, reader, nil, func() error { bound = true; return nil }); err == nil || bound {
		t.Fatalf("changed projection admitted: %v", err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("same-size projection mutation escaped snapshot")
	}
	if _, err = s.db.Exec(`DELETE FROM delegation_result_views WHERE message_id='mcp-result'`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("missing projection escaped tombstone")
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if err = s.WithSourceHistoryAdmission(t.Context(), nil, []MCPHistoryReference{saved}, ref.AttemptID, reader, nil, func() error { return nil }); err == nil {
		t.Fatal("cleared source was admitted")
	}
	if _, err = s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err != nil {
		t.Fatalf("whole-session clear retained tombstone: %v", err)
	}
}

func TestRootMCPHistoryRollsBackAndRejectsOverlap(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_mcp_history BEFORE INSERT ON mcp_root_history_v3 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRootMCPHistory(t.Context(), ref, "approved source"); err == nil {
		t.Fatal("failed marker was accepted")
	}
	if _, found, err := s.DelegationView(ref.MessageID); err != nil || found {
		t.Fatalf("partial projection committed: found=%t err=%v", found, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_mcp_history`); err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveRootMCPHistory(t.Context(), ref, "approved source")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "overlap", SessionID: "research", ExecutionID: root, Role: "user", Content: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false); err != nil {
		t.Fatal(err)
	}
	reader := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	if err = s.WithSourceHistoryAdmission(t.Context(), nil, []MCPHistoryReference{saved}, ref.AttemptID, reader, nil, func() error { return nil }); err == nil {
		t.Fatal("overlapping active attempts admitted")
	}
	_, err = s.Append(Message{ID: "late-mcp", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "mcp_web_search", Content: "late"})
	if err != nil {
		t.Fatal(err)
	}
	ref.MessageID = "late-mcp"
	if _, err = s.SaveRootMCPHistory(t.Context(), ref, "late"); err == nil {
		t.Fatal("late old-attempt source accepted")
	}
}

func TestRootMCPHistoryDetectsDeletedMessageAndRejectsCrossSession(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	forged := ref
	forged.SessionID = "other"
	if _, err := s.SaveRootMCPHistory(t.Context(), forged, "secret"); err == nil {
		t.Fatal("cross-session source accepted")
	}
	if _, found, err := s.DelegationView(ref.MessageID); err != nil || found {
		t.Fatalf("forged source wrote projection: %t %v", found, err)
	}
	if _, err := s.SaveRootMCPHistory(t.Context(), ref, "approved source"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM messages WHERE id='mcp-result'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
		t.Fatal("deleted source message escaped tombstone")
	}
}

func TestAmbiguousMCPHistoryVersionIsNotPromoted(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	if _, err := s.SaveRootMCPHistory(t.Context(), ref, "approved source"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO mcp_root_history_v2(message_id,session_id,execution_id,agent,attempt_id,server,tool,external_name,generation,view_rowid,view_bytes,view_digest) SELECT message_id,session_id,execution_id,agent,attempt_id,server,tool,external_name,generation,view_rowid,view_bytes,view_digest FROM mcp_root_history_v3`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM mcp_root_history_v3`); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || len(snapshot.MCPSources) != 0 {
		t.Fatalf("ambiguous source was promoted: %+v %v", snapshot.MCPSources, err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM mcp_root_history_v2`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("obsolete provenance survived clear: %d %v", count, err)
	}
}

func TestRootMCPHistorySurvivesDatabaseReopen(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	saved, err := s.SaveRootMCPHistory(t.Context(), ref, "approved source")
	if err != nil {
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
	defer func() { _ = reopened.Close() }()
	snapshot, err := reopened.ExactRootSnapshot(t.Context(), "research", root, 100, 4096)
	if err != nil || len(snapshot.MCPSources) != 1 || snapshot.MCPSources[0] != saved {
		t.Fatalf("source provenance lost on reopen: %+v %v", snapshot.MCPSources, err)
	}
}

func TestRootMCPHistoryRejectsNewerAttemptAfterAuditRow(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	goal, err := s.Append(Message{ID: "newer-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "newer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveRootMCPHistory(t.Context(), ref, "late private source"); err == nil {
		t.Fatal("late root source was accepted after newer goal")
	}
	if _, found, err := s.DelegationView(ref.MessageID); err != nil || found {
		t.Fatalf("late projection persisted: %t %v", found, err)
	}
}
