package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestHandoffKnownSourcesRejectsUnknownAndUnpairedActivity(t *testing.T) {
	for _, mode := range []string{"valid", "later call", "unknown tool", "missing source", "duplicate source", "conflicting source", "missing result", "duplicate result", "mismatched tool", "malformed calls", "duplicate call id", "nested handoff", "admitted sibling", "wrong sibling call", "reused sibling id", "overlapping sibling id", "orphan result", "pending call", "prior attempt", "prior missing proof", "prior invalid proof", "prior intent", "prior tool row", "prior late result", "prior reused id", "prior deleted result", "handoff outside checkpoint"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := rootMCPFixture(t)
			if _, err := s.db.Exec(`DELETE FROM messages WHERE id='mcp-result'`); err != nil {
				t.Fatal(err)
			}
			if mode == "prior attempt" || mode == "prior missing proof" || mode == "prior invalid proof" || mode == "prior intent" || mode == "prior tool row" || mode == "prior late result" || mode == "prior reused id" || mode == "prior deleted result" {
				if mode == "prior deleted result" {
					if _, err := s.AppendToolIntent(Message{ID: "old-deleted-intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"old-deleted","function":{"name":"delegate_other","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Append(Message{ID: "old-deleted-result", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "delegate_other", ToolCallID: "old-deleted", Content: "old"}); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Append(Message{ID: "old-derived", SessionID: "research", ExecutionID: root, Role: "assistant", Content: "derived from the deleted result"}); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior reused id" {
					if _, err := s.AppendToolIntent(Message{ID: "old-reused-intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"nested","function":{"name":"delegate_other","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Append(Message{ID: "old-reused-result", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "delegate_other", ToolCallID: "nested", Content: "old"}); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior late result" {
					if _, err := s.AppendToolIntent(Message{ID: "old-late-intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"old-late","function":{"name":"delegate_other","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior intent" {
					if _, err := s.AppendToolIntent(Message{ID: "old-intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"old","function":{"name":"echo","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior tool row" {
					if _, err := s.Append(Message{ID: "old-tool", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "unknown", ToolCallID: "old", Content: "old"}); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.FinishGoalAttempt(attempt.AttemptID, "completed"); err != nil {
					t.Fatal(err)
				}
				if mode == "prior deleted result" {
					if _, err := s.db.Exec(`DELETE FROM messages WHERE id='old-deleted-result'`); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior missing proof" {
					if _, err := s.db.Exec(`DELETE FROM tool_intent_attempts_v1 WHERE attempt_id=?`, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior invalid proof" {
					if _, err := s.db.Exec(`UPDATE tool_intent_attempts_v1 SET count_valid=0 WHERE attempt_id=?`, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
				}
				goal, err := s.Append(Message{ID: "next", SessionID: "research", ExecutionID: root, Role: "user", Content: "next"})
				if err != nil {
					t.Fatal(err)
				}
				if mode == "prior late result" {
					if _, err := s.Append(Message{ID: "old-late-result", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "delegate_other", ToolCallID: "old-late", Content: "late"}); err != nil {
						t.Fatal(err)
					}
				}
				attempt.AttemptID, err = s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
				if err != nil {
					t.Fatal(err)
				}
			}
			tool := "echo"
			if mode == "unknown tool" {
				tool = "shell"
			}
			args := `{"text":"evidence"}`
			calls, err := json.Marshal([]any{map[string]any{"id": "source-call", "function": map[string]string{"name": tool, "arguments": args}}})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "malformed calls" {
				calls = []byte(`not-json`)
			}
			if mode == "duplicate call id" {
				calls = []byte(`[{"id":"source-call","function":{"name":"echo"}},{"id":"source-call","function":{"name":"echo"}}]`)
			}
			if _, err = s.AppendToolIntent(Message{ID: "source-intent", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: string(calls)}, attempt.AttemptID); err != nil {
				t.Fatal(err)
			}
			resultTool := tool
			if mode == "mismatched tool" {
				resultTool = "clock.now"
			}
			if mode != "missing result" {
				if _, err = s.Append(Message{ID: "source", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: resultTool, ToolCallID: "source-call", Content: "evidence"}); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "duplicate result" {
				if _, err = s.Append(Message{ID: "duplicate", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: tool, ToolCallID: "source-call", Content: "duplicate"}); err != nil {
					t.Fatal(err)
				}
			}
			var controls []ControlHistoryReference
			if tool == "echo" && mode != "missing result" && mode != "mismatched tool" && mode != "malformed calls" && mode != "duplicate call id" {
				ref, err := s.SaveRootControlHistory(t.Context(), ControlHistoryReference{MessageID: "source", SessionID: "research", ExecutionID: root, Agent: "root", AttemptID: attempt.AttemptID, Class: "builtin.echo.v1"}, args, "evidence")
				if err != nil {
					t.Fatal(err)
				}
				if mode != "missing source" {
					controls = []ControlHistoryReference{ref}
				}
			}
			if mode == "orphan result" {
				if _, err = s.Append(Message{ID: "orphan", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "unknown", ToolCallID: "orphan", Content: "unproven"}); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "pending call" {
				if _, err = s.AppendToolIntent(Message{ID: "pending", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"pending","function":{"name":"echo","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "nested handoff" || mode == "admitted sibling" || mode == "wrong sibling call" || mode == "reused sibling id" || mode == "overlapping sibling id" || mode == "prior reused id" {
				if _, err = s.AppendToolIntent(Message{ID: "nested-intent", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"nested","function":{"name":"delegate_other","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
					t.Fatal(err)
				}
				if mode == "overlapping sibling id" {
					if _, err = s.AppendToolIntent(Message{ID: "nested-intent-2", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"nested","function":{"name":"delegate_other","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
						t.Fatal(err)
					}
				}
				if _, err = s.Append(Message{ID: "nested-result", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "delegate_other", ToolCallID: "nested", Content: "nested"}); err != nil {
					t.Fatal(err)
				}
				if mode == "reused sibling id" || mode == "overlapping sibling id" {
					if mode == "reused sibling id" {
						if _, err = s.AppendToolIntent(Message{ID: "nested-intent-2", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"nested","function":{"name":"delegate_other","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
							t.Fatal(err)
						}
					}
					if _, err = s.Append(Message{ID: "nested-result-2", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "delegate_other", ToolCallID: "nested", Content: "nested2"}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err = s.AppendToolIntent(Message{ID: "delegation-intent", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"delegate","function":{"name":"delegate_worker","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
				t.Fatal(err)
			}
			checkpoint, err := s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "handoff", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "delegate_worker", ToolCallID: "delegate", Content: "result"}); err != nil {
				t.Fatal(err)
			}
			if mode != "handoff outside checkpoint" {
				checkpoint, err = s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID)
				if err != nil {
					t.Fatal(err)
				}
			}
			if mode == "later call" {
				if _, err = s.AppendToolIntent(Message{ID: "later-intent", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: `[{"id":"later","function":{"name":"unknown","arguments":"{}"}}]`}, attempt.AttemptID); err != nil {
					t.Fatal(err)
				}
				if _, err = s.Append(Message{ID: "later-result", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "unknown", ToolCallID: "later", Content: "later"}); err != nil {
					t.Fatal(err)
				}
			}
			manifest := HandoffEvidenceManifest{Sources: HandoffEvidenceSources{SessionID: "research", RootID: root, Controls: controls}, Intents: &checkpoint}
			if mode == "duplicate source" {
				manifest.Sources.Controls = append(manifest.Sources.Controls, controls[0])
			}
			if mode == "conflicting source" {
				conflict := controls[0]
				conflict.ExecutionID = "other"
				manifest.Sources.Controls = append(manifest.Sources.Controls, conflict)
			}
			var siblings []ExactDelegationReference
			if mode == "prior late result" {
				siblings = append(siblings, ExactDelegationReference{MessageID: "old-late-result", SessionID: "research", ParentID: root, CallID: "old-late"})
			}
			if mode == "prior reused id" {
				siblings = append(siblings, ExactDelegationReference{MessageID: "old-reused-result", SessionID: "research", ParentID: root, CallID: "nested"}, ExactDelegationReference{MessageID: "nested-result", SessionID: "research", ParentID: root, CallID: "nested"})
			}
			if mode == "admitted sibling" || mode == "wrong sibling call" || mode == "reused sibling id" || mode == "overlapping sibling id" {
				call := "nested"
				if mode == "wrong sibling call" {
					call = "different"
				}
				siblings = []ExactDelegationReference{{MessageID: "nested-result", SessionID: "research", ParentID: root, CallID: call}}
				if mode == "reused sibling id" || mode == "overlapping sibling id" {
					siblings = append(siblings, ExactDelegationReference{MessageID: "nested-result-2", SessionID: "research", ParentID: root, CallID: "nested"})
				}
			}
			err = validateHandoffKnownSources(t.Context(), s.db, "research", ExactDelegationReference{MessageID: "handoff", ParentID: root}, manifest, siblings)
			if mode == "malformed calls" || mode == "duplicate call id" || mode == "duplicate source" || mode == "conflicting source" || mode == "duplicate result" || mode == "mismatched tool" {
				if !errors.Is(err, ErrHandoffRoundChanged) {
					t.Fatalf("invalid proof was not classified as unsafe: %v", err)
				}
			}
			if mode == "prior deleted result" && (err == nil || !strings.Contains(err.Error(), "tool result is missing or ambiguous")) {
				t.Fatalf("deleted prior result was not detected by occurrence pairing: %v", err)
			}
			if (err == nil) != (mode == "valid" || mode == "later call" || mode == "admitted sibling" || mode == "prior attempt" || mode == "reused sibling id" || mode == "prior reused id") {
				t.Fatalf("mode %s: %v", mode, err)
			}
		})
	}
}
