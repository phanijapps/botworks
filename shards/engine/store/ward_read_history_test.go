package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestWardReadReceiptBindsCallWardAndApprovedView(t *testing.T) {
	for _, child := range []bool{false, true} {
		t.Run(map[bool]string{false: "root", true: "child"}[child], func(t *testing.T) {
			t.Parallel()
			s, root, source := childMCPFixture(t)
			if err := s.SetSessionWard("research", "notes"); err != nil {
				t.Fatal(err)
			}
			execution, agent := root, "root"
			if child {
				execution, agent = source.ExecutionID, source.Agent
			}
			args := `{"path":"source.md"}`
			calls, err := json.Marshal([]map[string]any{{"id": "ward-call", "function": map[string]string{"name": "read", "arguments": args}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "ward-intent", SessionID: "research", ExecutionID: execution, Role: "assistant", Agent: agent, ToolCalls: string(calls)}); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "ward-result", SessionID: "research", ExecutionID: execution, Role: "tool", Agent: agent, ToolName: "read", ToolCallID: "ward-call", Content: "raw private source"}); err != nil {
				t.Fatal(err)
			}
			ref := WardReadHistoryReference{MessageID: "ward-result", SessionID: "research", RootID: root, ExecutionID: execution, Agent: agent, SourceNamed: child, AttemptID: source.AttemptID, Ward: domain.WardSourceIdentity{Ward: "notes", Token: strings.Repeat("a", 64), Policy: strings.Repeat("b", 64)}}
			pass := func(prepare, commit func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				return commit()
			}
			if _, err = s.SaveWardReadHistory(t.Context(), ref, `{"path":"other.md"}`, "approved", pass); err == nil {
				t.Fatal("mismatched persisted call accepted")
			}
			denied := errors.New("ward changed after preparation")
			guard := func(prepare, _ func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				return denied
			}
			if _, err = s.SaveWardReadHistory(t.Context(), ref, args, "approved", guard); !errors.Is(err, denied) {
				t.Fatalf("ward guard failure: %v", err)
			}
			var count int
			if err = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM ward_read_history_v1 WHERE message_id='ward-result')+(SELECT COUNT(*) FROM delegation_result_views WHERE message_id='ward-result')`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("guard failure committed partial receipt: %d %v", count, err)
			}
			saved, err := s.SaveWardReadHistory(t.Context(), ref, args, "approved", pass)
			if err != nil || saved.Seq <= 0 || saved.RowID <= 0 || saved.Bytes != int64(len("approved")) || len(saved.ArgsDigest) != 64 || len(saved.ViewDigest) != 64 {
				t.Fatalf("ward receipt: %+v %v", saved, err)
			}
			if err = s.ValidateWardReadHistory(t.Context(), saved); err != nil {
				t.Fatalf("saved receipt rejected: %v", err)
			}
			if _, err = s.db.Exec(`UPDATE ward_read_history_v1 SET outcome='failed' WHERE message_id='ward-result'`); err != nil {
				t.Fatal(err)
			}
			if err = s.ValidateWardReadHistory(t.Context(), saved); err == nil {
				t.Fatal("changed ward read outcome accepted")
			}
			if _, err = s.db.Exec(`UPDATE ward_read_history_v1 SET outcome='success' WHERE message_id='ward-result'`); err != nil {
				t.Fatal(err)
			}
			if !child {
				if _, err = s.db.Exec(`ALTER TABLE ward_read_history_v1 DROP COLUMN outcome`); err != nil {
					t.Fatal(err)
				}
				migrated, openErr := Open(s.Path())
				if openErr != nil {
					t.Fatal(openErr)
				}
				if err = migrated.ValidateWardReadHistory(t.Context(), saved); err != nil {
					_ = migrated.Close()
					t.Fatalf("legacy successful receipt did not migrate: %v", err)
				}
				if err = migrated.Close(); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 65536)
			if err != nil || len(snapshot.WardReads) != 1 || snapshot.WardReads[0].Reference != saved || (len(snapshot.WardReads[0].Origins) == 1) != child {
				t.Fatalf("ward read history not restored: %+v %v", snapshot.WardReads, err)
			}
			evidence, err := s.SnapshotWardReadEvidence(t.Context(), "research", root, snapshot.WardReads)
			if err != nil || len(evidence) != 1 || evidence[0].Text != "approved" || evidence[0].Failed {
				t.Fatalf("exact ward evidence: %+v %v", evidence, err)
			}
			readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}
			var origins []FeedOriginActor
			if child {
				origins = []FeedOriginActor{{ExecutionID: execution, ParentID: root, Agent: agent, Depth: 1}}
			}
			bound := false
			admit := func() error {
				return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{WardReads: []WardReadHistoryReference{saved}}, nil, false, source.AttemptID, readers, origins, func() error { bound = true; return nil })
			}
			if err = admit(); err != nil || !bound {
				t.Fatalf("valid ward read not admitted: %v", err)
			}
			if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='approveD' WHERE message_id='ward-result'`); err != nil {
				t.Fatal(err)
			}
			if err = s.ValidateWardReadHistory(t.Context(), saved); err == nil {
				t.Fatal("changed ward result was accepted")
			}
			if evidence, err = s.SnapshotWardReadEvidence(t.Context(), "research", root, snapshot.WardReads); err == nil || evidence != nil {
				t.Fatal("changed ward result was returned as evidence")
			}
			if _, err = s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 65536); err == nil {
				t.Fatal("history reconstruction accepted the changed ward result")
			}
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatal("changed ward result reached admission")
			}
			if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='approved' WHERE message_id='ward-result'`); err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(`UPDATE messages SET tool_calls=REPLACE(tool_calls,'source.md','otherx.md') WHERE id='ward-intent'`); err != nil {
				t.Fatal(err)
			}
			if err = s.ValidateWardReadHistory(t.Context(), saved); err == nil {
				t.Fatal("changed ward read arguments were accepted")
			}
			if _, err = s.db.Exec(`UPDATE messages SET tool_calls=? WHERE id='ward-intent'`, string(calls)); err != nil {
				t.Fatal(err)
			}
			if child {
				if _, err = s.db.Exec(`UPDATE executions SET parent_id=NULL WHERE id=?`, execution); err != nil {
					t.Fatal(err)
				}
				bound = false
				if err = admit(); err == nil || bound {
					t.Fatal("changed child ancestry reached admission")
				}
				if _, err = s.db.Exec(`UPDATE executions SET parent_id=? WHERE id=?`, root, execution); err != nil {
					t.Fatal(err)
				}
			}
			if err = s.SetSessionWard("research", "different"); err != nil {
				t.Fatal(err)
			}
			if err = s.ValidateWardReadHistory(t.Context(), saved); err == nil {
				t.Fatal("changed session ward was accepted")
			}
			if err = s.ClearSession("research"); err != nil {
				t.Fatal(err)
			}
			if err = s.db.QueryRow(`SELECT COUNT(*) FROM ward_read_history_v1 WHERE session_id='research'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("clear retained ward receipt: %d %v", count, err)
			}
		})
	}
}

func TestNestedWardReadAdmissionRechecksEveryAncestorAudit(t *testing.T) {
	t.Parallel()
	s, root, parent := childMCPFixture(t)
	if err := s.SetSessionWard("research", "notes"); err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateAuditedChildExecution("research", parent.ExecutionID, "worker", root, parent.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"path":"source.md"}`
	calls, err := json.Marshal([]map[string]any{{"id": "ward-call", "function": map[string]string{"name": "read", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "nested-intent", SessionID: "research", ExecutionID: child, Role: "assistant", Agent: "worker", ToolCalls: string(calls)}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "nested-result", SessionID: "research", ExecutionID: child, Role: "tool", Agent: "worker", ToolName: "read", ToolCallID: "ward-call"}); err != nil {
		t.Fatal(err)
	}
	ref := WardReadHistoryReference{MessageID: "nested-result", SessionID: "research", RootID: root, ExecutionID: child, Agent: "worker", SourceNamed: true, AttemptID: parent.AttemptID, Ward: domain.WardSourceIdentity{Ward: "notes", Token: strings.Repeat("a", 64), Policy: strings.Repeat("b", 64)}}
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
	origins := []FeedOriginActor{{ExecutionID: parent.ExecutionID, ParentID: root, Agent: parent.Agent, Depth: 1}, {ExecutionID: child, ParentID: parent.ExecutionID, Agent: "worker", Depth: 2}}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}
	bound := false
	admit := func() error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{WardReads: []WardReadHistoryReference{saved}}, nil, false, parent.AttemptID, readers, origins, func() error { bound = true; return nil })
	}
	if err = admit(); err != nil || !bound {
		t.Fatalf("valid nested source rejected: %v", err)
	}
	occurrences := []WardReadOccurrence{{Reference: saved, Origins: []FeedOriginActor{origins[1], origins[0]}}}
	if evidence, err := s.SnapshotWardReadEvidence(t.Context(), "research", root, occurrences); err != nil || len(evidence) != 1 || evidence[0].Text != "approved" {
		t.Fatalf("nested evidence unavailable: %+v %v", evidence, err)
	}
	extra := append(append([]FeedOriginActor(nil), occurrences[0].Origins...), FeedOriginActor{ExecutionID: "unrelated", ParentID: root, Agent: "other", Depth: 1})
	if evidence, err := s.SnapshotWardReadEvidence(t.Context(), "research", root, []WardReadOccurrence{{Reference: saved, Origins: extra}}); err == nil || evidence != nil {
		t.Fatal("unrelated ancestry was accepted")
	}
	if _, err = s.db.Exec(`DELETE FROM guarded_child_native_audits_v1 WHERE execution_id=?`, parent.ExecutionID); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("nested read admitted after its ancestor audit was removed")
	}
	if evidence, err := s.SnapshotWardReadEvidence(t.Context(), "research", root, occurrences); err == nil || evidence != nil {
		t.Fatal("nested evidence escaped changed ancestor audit")
	}
}
