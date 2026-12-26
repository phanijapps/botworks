package store

import (
	"encoding/json"
	"testing"

	"zbot/zh/domain"
)

func childControlFixture(t *testing.T) (*Store, string, ControlHistoryReference, string) {
	t.Helper()
	s, root, child := childMCPFixture(t)
	args := `{"text":"hello"}`
	calls, err := json.Marshal([]any{map[string]any{"id": "control-call", "function": map[string]string{"name": "echo", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "child-control-intent", SessionID: "research", ExecutionID: child.ExecutionID, Agent: child.Agent, Role: "assistant", ToolCalls: string(calls)}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "child-control-result", SessionID: "research", ExecutionID: child.ExecutionID, Agent: child.Agent, Role: "tool", ToolName: "echo", ToolCallID: "control-call", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	ref := ControlHistoryReference{MessageID: "child-control-result", SessionID: "research", ExecutionID: child.ExecutionID, Agent: child.Agent, SourceNamed: true, AttemptID: child.AttemptID, Class: "builtin.echo.v1"}
	return s, root, ref, args
}

func TestChildControlReceiptIsAtomicAndAttemptBound(t *testing.T) {
	t.Parallel()
	s, root, ref, args := childControlFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_child_control BEFORE INSERT ON guarded_child_control_history_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveChildControlHistory(t.Context(), root, ref, args, "hello"); err == nil {
		t.Fatal("accepted failed child receipt")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial child projection persisted: %d %v", count, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_child_control`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveChildControlHistory(t.Context(), root, ref, `{"text":"changed"}`, "hello"); err == nil {
		t.Fatal("accepted different call arguments")
	}
	saved, err := s.SaveChildControlHistory(t.Context(), root, ref, args, "hello")
	if err != nil || saved.Seq <= 0 || saved.RowID <= 0 || saved.ArgsDigest == "" || saved.ViewDigest == "" {
		t.Fatalf("missing child occurrence identity: %+v %v", saved, err)
	}
	if err = s.ClearSession(ref.SessionID); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM guarded_child_control_history_v1`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("clear retained child control receipt: %d %v", count, err)
	}
}

func TestChildControlAuditDoesNotPromoteOldAncestor(t *testing.T) {
	t.Parallel()
	s, root, ref, args := childControlFixture(t)
	if _, err := s.db.Exec(`DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=?`, ref.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAuditedChildExecution(ref.SessionID, ref.ExecutionID, "nested", root, ref.AttemptID); err == nil {
		t.Fatal("old parent granted control audit to nested child")
	}
	if _, err := s.SaveChildControlHistory(t.Context(), root, ref, args, "hello"); err == nil {
		t.Fatal("unmarked child receipt accepted")
	}
}

func TestChildControlSnapshotRechecksSourceAndAncestry(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"view", "call", "marker", "message"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, ref, args := childControlFixture(t)
			saved, err := s.SaveChildControlHistory(t.Context(), root, ref, args, "hello")
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
			if err != nil || len(snapshot.ChildControls) != 1 || snapshot.ChildControls[0].Reference != saved || len(snapshot.ChildControls[0].Origins) != 1 {
				t.Fatalf("child snapshot: %+v %v", snapshot.ChildControls, err)
			}
			query := `UPDATE delegation_result_views SET view='HELLO' WHERE message_id='child-control-result'`
			switch mutation {
			case "call":
				query = `UPDATE messages SET tool_calls=replace(tool_calls,'hello','other') WHERE id='child-control-intent'`
			case "marker":
				query = `DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=(SELECT execution_id FROM guarded_child_control_history_v1 LIMIT 1)`
			case "message":
				query = `DELETE FROM messages WHERE id='child-control-result'`
			}
			if _, err = s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			if _, err = s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000); err == nil {
				t.Fatalf("accepted changed child %s", mutation)
			}
		})
	}
}

func TestChildControlAdmissionRechecksReceiptAndMarker(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"view", "marker", "mcp marker", "receipt"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, ref, args := childControlFixture(t)
			if _, err := s.SaveChildControlHistory(t.Context(), root, ref, args, "hello"); err != nil {
				t.Fatal(err)
			}
			snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
			if err != nil || len(snapshot.ChildControls) != 1 {
				t.Fatalf("child snapshot: %+v %v", snapshot.ChildControls, err)
			}
			readers := []domain.Actor{{SessionID: ref.SessionID, ExecutionID: root, Agent: "root"}}
			bound := false
			admit := func() error {
				return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{ChildControls: snapshot.ChildControls, VerifyChildControls: true}, nil, false, ref.AttemptID, readers, nil, func() error { bound = true; return nil })
			}
			if err = admit(); err != nil || !bound {
				t.Fatalf("valid child not admitted: %v", err)
			}
			query := `UPDATE delegation_result_views SET view='HELLO' WHERE message_id='child-control-result'`
			switch mutation {
			case "marker":
				query = `DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=(SELECT execution_id FROM guarded_child_control_history_v1 LIMIT 1)`
			case "mcp marker":
				query = `DELETE FROM guarded_child_mcp_audits_v1 WHERE execution_id=(SELECT execution_id FROM guarded_child_control_history_v1 LIMIT 1)`
			case "receipt":
				query = `DELETE FROM guarded_child_control_history_v1 WHERE message_id='child-control-result'`
			}
			if _, err = s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatalf("changed child %s admitted: %v", mutation, err)
			}
		})
	}
}

func TestChildControlCoverageDetectsMissingReceiptAndAudit(t *testing.T) {
	t.Parallel()
	s, root, ref, _ := childControlFixture(t)
	snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
	if err != nil || snapshot.ChildControlCoverage.Unmarked || snapshot.ChildControlCoverage.FirstUnrecordedSeq <= 0 {
		t.Fatalf("missing child occurrence not detected: %+v %v", snapshot.ChildControlCoverage, err)
	}
	if _, err = s.db.Exec(`DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=?`, ref.ExecutionID); err != nil {
		t.Fatal(err)
	}
	snapshot, err = s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
	if err != nil || !snapshot.ChildControlCoverage.Unmarked {
		t.Fatalf("missing child audit not detected: %+v %v", snapshot.ChildControlCoverage, err)
	}
}

func TestEmptyActiveTreeRejectsOrphanedControlArtifacts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, insert string }{
		{"audit", `INSERT INTO guarded_child_control_audits_v1(execution_id,session_id,root_execution_id,parent_id,agent,attempt_id) VALUES('missing','research',?,?,'worker','attempt')`},
		{"source", `INSERT INTO guarded_child_control_history_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id,class,args_digest,view_rowid,view_bytes,view_digest) VALUES('missing','research',?,?,'worker','attempt','builtin.echo.v1','hash',1,0,'hash')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, root, _ := rootMCPFixture(t)
			if _, err := s.db.Exec(tc.insert, root, "missing"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 4096); err == nil {
				t.Fatal("empty-tree preflight missed orphaned child control artifact")
			}
		})
	}
}

func TestNestedChildControlRetainsFullAncestry(t *testing.T) {
	t.Parallel()
	s, root, parent, args := childControlFixture(t)
	if _, err := s.SaveChildControlHistory(t.Context(), root, parent, args, "hello"); err != nil {
		t.Fatal(err)
	}
	nested, err := s.CreateAuditedChildExecution(parent.SessionID, parent.ExecutionID, "nested", root, parent.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	calls, err := json.Marshal([]any{map[string]any{"id": "nested-call", "function": map[string]string{"name": "echo", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "nested-control-intent", SessionID: parent.SessionID, ExecutionID: nested, Agent: "nested", Role: "assistant", ToolCalls: string(calls)}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "nested-control-result", SessionID: parent.SessionID, ExecutionID: nested, Agent: "nested", Role: "tool", ToolName: "echo", ToolCallID: "nested-call", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	ref := ControlHistoryReference{MessageID: "nested-control-result", SessionID: parent.SessionID, ExecutionID: nested, Agent: "nested", SourceNamed: true, AttemptID: parent.AttemptID, Class: "builtin.echo.v1"}
	if _, err = s.SaveChildControlHistory(t.Context(), root, ref, args, "hello"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), parent.SessionID, root, 100, 10000)
	if err != nil || len(snapshot.ChildControls) != 2 {
		t.Fatalf("nested snapshot: %+v %v", snapshot.ChildControls, err)
	}
	for _, item := range snapshot.ChildControls {
		if item.Reference.MessageID == ref.MessageID {
			if len(item.Origins) != 2 || item.Origins[0].ExecutionID != nested || item.Origins[1].ExecutionID != parent.ExecutionID {
				t.Fatalf("nested ancestry: %+v", item.Origins)
			}
			return
		}
	}
	t.Fatal("nested receipt missing")
}

func TestChildControlRefusalIsAtomicAndRevalidated(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"projection", "call", "marker", "receipt"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, ref, args := childControlFixture(t)
			ref.Class = "echo"
			if _, err := s.db.Exec(`CREATE TRIGGER reject_child_refusal BEFORE INSERT ON guarded_child_control_history_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
				t.Fatal(err)
			}
			if saved, err := s.SaveChildControlRefusalReference(t.Context(), root, ref, args); err == nil || saved != (ControlHistoryReference{}) {
				t.Fatalf("failed receipt returned a usable identity: %+v %v", saved, err)
			}
			var count int
			if err := s.db.QueryRow(`SELECT COUNT(*) FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&count); err != nil || count != 0 {
				t.Fatalf("partial refusal projection: %d %v", count, err)
			}
			if _, err := s.db.Exec(`DROP TRIGGER reject_child_refusal`); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveChildControlRefusal(t.Context(), root, ref, `{"text":"changed"}`); err == nil {
				t.Fatal("accepted changed arguments")
			}
			saved, err := s.SaveChildControlRefusalReference(t.Context(), root, ref, args)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
			if err != nil || len(snapshot.ChildControls) != 1 || snapshot.ChildControlCoverage.FirstUnrecordedSeq != 0 {
				t.Fatalf("refusal snapshot: %+v %v", snapshot.ChildControls, err)
			}
			if saved != snapshot.ChildControls[0].Reference {
				t.Fatalf("committed identity differs from snapshot: %+v %+v", saved, snapshot.ChildControls[0].Reference)
			}
			readers := []domain.Actor{{SessionID: ref.SessionID, ExecutionID: root, Agent: "root"}}
			admit := func() error {
				return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{ChildControls: snapshot.ChildControls, VerifyChildControls: true}, nil, false, ref.AttemptID, readers, nil, func() error { return nil })
			}
			if err = admit(); err != nil {
				t.Fatalf("valid refusal denied: %v", err)
			}
			query := `UPDATE delegation_result_views SET view='changed' WHERE message_id='child-control-result'`
			switch mutation {
			case "call":
				query = `UPDATE messages SET tool_calls=replace(tool_calls,'hello','other') WHERE id='child-control-intent'`
			case "marker":
				query = `DELETE FROM guarded_child_control_audits_v1 WHERE execution_id=(SELECT execution_id FROM guarded_child_control_history_v1 LIMIT 1)`
			case "receipt":
				query = `DELETE FROM guarded_child_control_history_v1 WHERE message_id='child-control-result'`
			}
			if _, err = s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			if err = admit(); err == nil {
				t.Fatalf("accepted altered %s", mutation)
			}
		})
	}
}
