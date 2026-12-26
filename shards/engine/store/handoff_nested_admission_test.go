package store

import (
	"encoding/json"
	"testing"

	"zbot/zh/domain"
)

func TestNestedHandoffsRequireEveryCheckpointAndParentChain(t *testing.T) {
	for _, mode := range []string{"valid", "missing inner manifest", "missing inner occurrence", "changed parent", "changed source", "missing source"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := rootMCPFixture(t)
			if _, err := s.db.Exec(`DELETE FROM messages WHERE id='mcp-result'`); err != nil {
				t.Fatal(err)
			}
			outer, err := s.CreateAuditedChildExecution("research", root, "planner", root, attempt.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			inner, err := s.CreateAuditedChildExecution("research", outer, "researcher", root, attempt.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range []struct{ id, exec, agent, calls string }{
				{"root-intent", root, "root", `[{"id":"outer-call","function":{"name":"delegate_planner","arguments":"{}"}}]`},
				{"child-intent", outer, "planner", `[{"id":"inner-call","function":{"name":"delegate_researcher","arguments":"{}"}}]`},
			} {
				if _, err = s.AppendToolIntent(Message{ID: item.id, SessionID: "research", ExecutionID: item.exec, Agent: item.agent, Role: "assistant", ToolCalls: item.calls}, attempt.AttemptID); err != nil {
					t.Fatal(err)
				}
			}
			args := `{"text":"nested source"}`
			if _, err = s.AppendToolIntent(Message{ID: "source-intent", SessionID: "research", ExecutionID: inner, Agent: "researcher", Role: "assistant", ToolCalls: `[{"id":"source-call","function":{"name":"echo","arguments":"{\"text\":\"nested source\"}"}}]`}, attempt.AttemptID); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "source-result", SessionID: "research", ExecutionID: inner, Agent: "researcher", Role: "tool", ToolName: "echo", ToolCallID: "source-call", Content: "nested source"}); err != nil {
				t.Fatal(err)
			}
			control, err := s.SaveChildControlHistory(t.Context(), root, ControlHistoryReference{MessageID: "source-result", SessionID: "research", ExecutionID: inner, Agent: "researcher", SourceNamed: true, AttemptID: attempt.AttemptID, Class: "builtin.echo.v1"}, args, "nested source")
			if err != nil {
				t.Fatal(err)
			}
			controlSource := ChildControlHistoryReference{Reference: control, RootExecutionID: root, Origins: []FeedOriginActor{{ExecutionID: inner, ParentID: outer, Agent: "researcher", Depth: 2}, {ExecutionID: outer, ParentID: root, Agent: "planner", Depth: 1}}}
			for _, item := range []struct{ id, exec, name, call, body string }{
				{"inner-result", outer, "delegate_researcher", "inner-call", "inner answer"},
				{"outer-result", root, "delegate_planner", "outer-call", "outer answer"},
			} {
				if _, err = s.Append(Message{ID: item.id, SessionID: "research", ExecutionID: item.exec, Role: "tool", ToolName: item.name, ToolCallID: item.call, Content: item.body}); err != nil {
					t.Fatal(err)
				}
			}
			for _, item := range []struct{ id, child, call string }{{"outer", outer, "outer-call"}, {"inner", inner, "inner-call"}} {
				payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": item.child, "call_id": item.call}})
				if err != nil {
					t.Fatal(err)
				}
				if err = s.AppendEvent(Event{ID: "start-" + item.id, SessionID: "research", ExecutionID: item.child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
					t.Fatal(err)
				}
			}
			checkpoint, err := s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			sources := HandoffEvidenceSources{SessionID: "research", RootID: root, ChildControls: []ChildControlHistoryReference{controlSource}}
			views, err := s.SnapshotHandoffEvidence(t.Context(), sources)
			if err != nil {
				t.Fatal(err)
			}
			candidate := HandoffEvidenceManifest{Sources: sources, Views: views, Intents: &checkpoint}
			var refs []HandoffManifestReference
			for _, item := range []struct{ id, parent, child, call, body string }{{"inner", outer, inner, "inner-call", "inner answer"}, {"outer", root, outer, "outer-call", "outer answer"}} {
				payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": item.child, "call_id": item.call}})
				if err != nil {
					t.Fatal(err)
				}
				completion := Event{ID: "done-" + item.id, SessionID: "research", ExecutionID: item.child, Kind: "delegation_completed", Payload: string(payload)}
				if err = s.SaveExactDelegationWithEvidence(item.id+"-result", "research", item.parent, item.child, "receipt", item.body, true, completion, candidate); err != nil {
					t.Fatal(err)
				}
				ref, _, err := s.SnapshotHandoffManifest(t.Context(), "research", item.parent, item.id+"-result")
				if err != nil {
					t.Fatal(err)
				}
				refs = append(refs, ref)
			}
			candidate.Sources.Delegations = []ExactDelegationReference{refs[0].Delegation}
			candidate.Views, err = s.SnapshotHandoffEvidence(t.Context(), candidate.Sources)
			if err != nil {
				t.Fatal(err)
			}
			final, err := s.FinalizeHandoffRound(t.Context(), refs, candidate)
			if err != nil {
				t.Fatal(err)
			}
			native := NativeSourceHistory{Delegations: []ExactDelegationReference{final[0].Delegation, final[1].Delegation}, HandoffManifests: final, RequireHandoffCheckpoints: true, ChildControls: []ChildControlHistoryReference{controlSource}}
			if mode == "missing inner manifest" {
				native.HandoffManifests = final[1:]
			}
			if mode == "missing inner occurrence" {
				native.Delegations = native.Delegations[1:]
			}
			if mode == "changed parent" {
				if _, err := s.db.Exec(`UPDATE executions SET parent_id=? WHERE id=?`, root, inner); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "changed source" {
				if _, err := s.db.Exec(`UPDATE delegation_result_views SET view='changed' WHERE message_id='source-result'`); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "missing source" {
				native.ChildControls = nil
			}
			readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}
			origins := []FeedOriginActor{{ExecutionID: outer, ParentID: root, Agent: "planner", Depth: 1}, {ExecutionID: inner, ParentID: outer, Agent: "researcher", Depth: 2}}
			bound := false
			err = s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, native, nil, false, attempt.AttemptID, readers, origins, func() error { bound = true; return nil })
			if (err == nil && bound) != (mode == "valid") {
				t.Fatalf("mode=%s bound=%t err=%v", mode, bound, err)
			}
		})
	}
}
