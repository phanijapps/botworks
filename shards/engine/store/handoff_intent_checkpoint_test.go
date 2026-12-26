package store

import (
	"encoding/json"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestHandoffIntentCheckpointRechecksPrefix(t *testing.T) {
	for _, change := range []string{"none", "later intent", "changed intent", "deleted occurrence", "counter changed", "wrong root"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := rootMCPFixture(t)
			row := Message{ID: "intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: `[{"id":"call","function":{"name":"echo","arguments":"private-argument"}}]`}
			if _, err := s.AppendToolIntent(row, attempt.AttemptID); err != nil {
				t.Fatal(err)
			}
			checkpoint, err := s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID)
			if err != nil || len(checkpoint.Intents) != 1 {
				t.Fatalf("checkpoint: %+v %v", checkpoint, err)
			}
			data, err := json.Marshal(checkpoint)
			if err != nil || strings.Contains(string(data), "private-argument") {
				t.Fatal("checkpoint retained private call arguments")
			}
			if change == "later intent" {
				row.ID = "later"
				if _, err = s.AppendToolIntent(row, attempt.AttemptID); err != nil {
					t.Fatal(err)
				}
			}
			query := map[string]string{
				"changed intent":     `UPDATE messages SET tool_calls='[]' WHERE id='intent'`,
				"deleted occurrence": `DELETE FROM messages WHERE id='intent'; DELETE FROM tool_intent_receipts_v1 WHERE message_id='intent'; DELETE FROM tool_intent_bindings_v1 WHERE message_id='intent'`,
				"counter changed":    `UPDATE tool_intent_attempts_v1 SET intent_count=intent_count+1 WHERE session_id='research'`,
			}[change]
			if query != "" {
				if _, err = s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			if change == "wrong root" {
				root = "other"
			}
			err = validateHandoffIntentCheckpoint(t.Context(), s.db, "research", root, checkpoint)
			if (err == nil) != (change == "none" || change == "later intent") {
				t.Fatalf("change %s: %v", change, err)
			}
		})
	}
}

func TestHandoffIntentCheckpointIsRecheckedUnderAdmissionLease(t *testing.T) {
	t.Parallel()
	s, root, attempt := rootMCPFixture(t)
	if _, err := s.db.Exec(`DELETE FROM messages WHERE id='mcp-result'`); err != nil {
		t.Fatal(err)
	}
	args := `{"text":"evidence"}`
	sourceCalls, err := json.Marshal([]any{map[string]any{"id": "source-call", "function": map[string]string{"name": "echo", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AppendToolIntent(Message{ID: "source-intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: string(sourceCalls)}, attempt.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "source", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "echo", ToolCallID: "source-call", Content: "evidence"}); err != nil {
		t.Fatal(err)
	}
	control, err := s.SaveRootControlHistory(t.Context(), ControlHistoryReference{MessageID: "source", SessionID: "research", ExecutionID: root, Agent: "root", AttemptID: attempt.AttemptID, Class: "builtin.echo.v1"}, args, "evidence")
	if err != nil {
		t.Fatal(err)
	}
	row := Message{ID: "intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: `[{"id":"call","function":{"name":"delegate_worker","arguments":"{}"}}]`}
	if _, err := s.AppendToolIntent(row, attempt.AttemptID); err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateAuditedChildExecution("research", root, "worker", root, attempt.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "delegate_worker", ToolCallID: "call", Content: "full"}); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AppendEvent(Event{ID: "start", SessionID: "research", ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	sources := HandoffEvidenceSources{SessionID: "research", RootID: root, Controls: []ControlHistoryReference{control}}
	views, err := s.SnapshotHandoffEvidence(t.Context(), sources)
	if err != nil {
		t.Fatal(err)
	}
	manifest := HandoffEvidenceManifest{Sources: sources, Views: views, Intents: &checkpoint}
	completion := Event{ID: "done", SessionID: "research", ExecutionID: child, Kind: "delegation_completed", Payload: string(payload)}
	if err = s.SaveExactDelegationWithEvidence("result", "research", root, child, "compact", "full", true, completion, manifest); err != nil {
		t.Fatal(err)
	}
	ref, _, err := s.SnapshotHandoffManifest(t.Context(), "research", root, "result")
	if err != nil {
		t.Fatal(err)
	}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}
	native := NativeSourceHistory{Delegations: []ExactDelegationReference{ref.Delegation}, HandoffManifests: []HandoffManifestReference{ref}, RequireHandoffCheckpoints: true, Controls: []ControlHistoryReference{control}}
	bound := false
	admit := func() error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, native, nil, false, attempt.AttemptID, readers, nil, func() error { bound = true; return nil })
	}
	if err = admit(); err != nil || !bound {
		t.Fatalf("valid checkpoint rejected: %v", err)
	}
	native.Delegations = append(native.Delegations, ref.Delegation)
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("accepted a delegation without a distinct checkpoint")
	}
	native.Delegations = native.Delegations[:1]
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='changed!' WHERE message_id='source'`); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("changed source passed admission")
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='evidence' WHERE message_id='source'`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id='intent'; DELETE FROM tool_intent_receipts_v1 WHERE message_id='intent'; DELETE FROM tool_intent_bindings_v1 WHERE message_id='intent'`); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("deleted checkpoint passed admission")
	}
}

func TestHandoffIntentCheckpointBoundsOptionalCapture(t *testing.T) {
	t.Parallel()
	s, root, attempt := rootMCPFixture(t)
	row := Message{ID: "large-intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: strings.Repeat("x", 256*1024+1)}
	if _, err := s.AppendToolIntent(row, attempt.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID); err == nil {
		t.Fatal("optional checkpoint copied oversized intent")
	}
	if got, err := s.SnapshotToolIntents(t.Context(), "research", attempt.AttemptID); err != nil || len(got) != 1 {
		t.Fatalf("ordinary audit lost bounded intent: %+v %v", got, err)
	}
}
