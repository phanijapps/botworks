package store

import (
	"encoding/json"
	"testing"

	"zbot/zh/domain"
)

func controlFixture(t *testing.T) (*Store, ControlHistoryReference, string) {
	t.Helper()
	s, root, prior := rootMCPFixture(t)
	args := `{"text":"hello"}`
	calls, err := json.Marshal([]any{map[string]any{"id": "control-call", "function": map[string]string{"name": "echo", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "control-intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: string(calls)}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "control-result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "echo", ToolCallID: "control-call", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	return s, ControlHistoryReference{MessageID: "control-result", SessionID: "research", ExecutionID: root, Agent: "root", AttemptID: prior.AttemptID, Class: "builtin.echo.v1"}, args
}

func TestRootControlReceiptIsAtomicAndBoundToCall(t *testing.T) {
	t.Parallel()
	s, ref, args := controlFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_control BEFORE INSERT ON control_root_history_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello"); err == nil {
		t.Fatal("accepted a failed receipt")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("projection survived failed receipt: %d %v", count, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_control`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRootControlHistory(t.Context(), ref, `{"text":"changed"}`, "hello"); err == nil {
		t.Fatal("accepted arguments not present in the saved call")
	}
	saved, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshot(t.Context(), ref.SessionID, ref.ExecutionID, 100, 10000)
	if err != nil || len(snapshot.ControlSources) != 1 || snapshot.ControlSources[0] != saved {
		t.Fatalf("snapshot: %+v %v", snapshot.ControlSources, err)
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='HELLO' WHERE message_id=?`, ref.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExactRootSnapshot(t.Context(), ref.SessionID, ref.ExecutionID, 100, 10000); err == nil {
		t.Fatal("accepted changed approved view")
	}
	if err = s.ClearSession(ref.SessionID); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM control_root_history_v1`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("clear retained control receipt: %d %v", count, err)
	}
}

func TestControlAdmissionRechecksProjectionAndCallUnderLease(t *testing.T) {
	t.Parallel()
	for _, mutate := range []string{"projection", "intent"} {
		t.Run(mutate, func(t *testing.T) {
			t.Parallel()
			s, ref, args := controlFixture(t)
			saved, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello")
			if err != nil {
				t.Fatal(err)
			}
			readers := []domain.Actor{{SessionID: ref.SessionID, ExecutionID: ref.ExecutionID, Agent: "root"}}
			bound := false
			admit := func() error {
				return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Controls: []ControlHistoryReference{saved}}, nil, false, ref.AttemptID, readers, nil, func() error { bound = true; return nil })
			}
			if err = admit(); err != nil || !bound {
				t.Fatalf("valid occurrence not admitted: %v", err)
			}
			query := `UPDATE delegation_result_views SET view='HELLO' WHERE message_id='control-result'`
			if mutate == "intent" {
				query = `UPDATE messages SET tool_calls=replace(tool_calls,'hello','other') WHERE id='control-intent'`
			}
			if _, err = s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatalf("changed %s admitted: %v", mutate, err)
			}
		})
	}
}
