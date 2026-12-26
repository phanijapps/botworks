package store

import (
	"testing"
	"time"
)

func childNativeFetchFixture(t *testing.T) (*Store, string, MCPHistoryReference, string) {
	t.Helper()
	s, root, child := childMCPFixture(t)
	args := `{"url":"https://example.invalid"}`
	appendNativeFetchIntent(t, s, child.ExecutionID, args)
	if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: child.ExecutionID, Agent: child.Agent, Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw"}); err != nil {
		t.Fatal(err)
	}
	return s, root, child, args
}

func TestChildNativeFetchReceiptIsAtomicAndCleared(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_child_native BEFORE INSERT ON guarded_child_native_fetch_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	save := func() error {
		return s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "approved", time.Now(), true)
	}
	if err := save(); err == nil {
		t.Fatal("accepted failed child receipt")
	}
	var count int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM delegation_result_views WHERE message_id='fetch') + (SELECT COUNT(*) FROM source_reuse_metadata WHERE message_id='fetch')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial commit: %d %v", count, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_child_native`); err != nil {
		t.Fatal(err)
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM guarded_child_native_fetch_v1 h JOIN guarded_child_native_audits_v1 a ON a.execution_id=h.execution_id AND a.attempt_id=h.attempt_id WHERE h.message_id='fetch'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("missing guarded source: %d %v", count, err)
	}
	if err := s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM guarded_child_native_fetch_v1`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("clear retained child source: %d %v", count, err)
	}
}

func TestChildNativeAuditRejectsLegacyAncestorAndLateSave(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if _, err := s.db.Exec(`DELETE FROM guarded_child_native_audits_v1 WHERE execution_id=?`, child.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAuditedChildExecution("research", child.ExecutionID, "nested", root, child.AttemptID); err == nil {
		t.Fatal("legacy parent granted native coverage to child")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM executions WHERE session_id='research' AND agent='nested'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unmarked nested child committed: %d %v", count, err)
	}
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "view", time.Now(), true); err == nil {
		t.Fatal("unmarked child source accepted")
	}
}

func TestChildNativeFetchRejectsChangedArguments(t *testing.T) {
	t.Parallel()
	s, root, child, _ := childNativeFetchFixture(t)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, `{"url":"https://other.invalid"}`, "view", time.Now(), true); err == nil {
		t.Fatal("saved child source with different arguments from its tool call")
	}
}

func TestChildNativeFetchRejectsFinishedNewerAttempt(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	finishNewerAttempt(t, s, root)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "view", time.Now(), true); err == nil {
		t.Fatal("old child source committed after newer attempt")
	}
}

func TestEmptyActiveTreeRejectsOrphanedNativeArtifacts(t *testing.T) {
	for _, tc := range []struct{ name, insert string }{
		{"audit", `INSERT INTO guarded_child_native_audits_v1(execution_id,session_id,root_execution_id,parent_id,agent,attempt_id) VALUES('missing','research',? ,?,'worker','attempt')`},
		{"source", `INSERT INTO guarded_child_native_fetch_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id,args_digest,fetched_at,reusable,view_rowid,view_bytes,view_digest) VALUES('missing','research',? ,?,'worker','attempt','hash','time',1,1,0,'hash')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, root, _ := rootMCPFixture(t)
			if _, err := s.db.Exec(tc.insert, root, "missing"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ExactRootSnapshot(t.Context(), "research", root, 100, 4096); err == nil {
				t.Fatal("empty-tree preflight missed orphaned native artifact")
			}
		})
	}
}
