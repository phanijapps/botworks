package store

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestExactDelegationSnapshotRechecksEveryOccurrenceComponent(t *testing.T) {
	for _, mutation := range []string{"none", "exact", "raw", "compact", "tool name", "start", "completion", "start metadata", "completion metadata", "child", "missing lifecycle", "missing compact guard", "missing exact", "missing presence", "changed presence", "missing exact and presence"} {
		t.Run(mutation, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			root, err := s.EnsureSession("s", "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := s.CreateChildExecution("s", root, "worker")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Append(Message{ID: "result", SessionID: "s", ExecutionID: root, Role: "tool", ToolName: "delegate_worker", ToolCallID: "call", Content: "complete evidence"}); err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AppendEvent(Event{ID: "start", SessionID: "s", ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
				t.Fatal(err)
			}
			completion := Event{ID: "done", SessionID: "s", ExecutionID: child, Kind: "delegation_completed", Payload: string(payload)}
			if err := s.SaveExactDelegationHandoff("result", "s", root, child, "compact", "complete evidence", true, completion); err != nil {
				t.Fatal(err)
			}
			ref, exact, err := s.SnapshotExactDelegation(t.Context(), "s", root, "result")
			if err != nil || exact != "complete evidence" {
				t.Fatalf("snapshot=%+v exact=%q err=%v", ref, exact, err)
			}
			query := map[string]string{
				"exact":                      `UPDATE delegation_exact_views_v1 SET view='changed' WHERE message_id='result'`,
				"raw":                        `UPDATE messages SET content='changed' WHERE id='result'`,
				"compact":                    `UPDATE delegation_result_views SET view='changed' WHERE message_id='result'`,
				"tool name":                  `UPDATE messages SET tool_name='delegate_other' WHERE id='result'`,
				"start":                      `DELETE FROM timeline_events WHERE id='start'`,
				"completion":                 `DELETE FROM timeline_events WHERE id='done'`,
				"start metadata":             `UPDATE timeline_events SET payload=json_set(payload,'$.extra','changed') WHERE id='start'`,
				"completion metadata":        `UPDATE timeline_events SET payload=json_set(payload,'$.extra','changed') WHERE id='done'`,
				"child":                      `UPDATE executions SET parent_id=NULL WHERE id=?`,
				"missing lifecycle":          `DELETE FROM delegation_exact_lifecycle_v1 WHERE message_id='result'`,
				"missing compact guard":      `DELETE FROM delegation_exact_compact_guard_v1 WHERE message_id='result'`,
				"missing exact":              `DELETE FROM delegation_exact_views_v1 WHERE message_id='result'`,
				"missing presence":           `DELETE FROM delegation_exact_presence_v1 WHERE message_id='result'`,
				"changed presence":           `UPDATE delegation_exact_presence_v1 SET call_id='different' WHERE message_id='result'`,
				"missing exact and presence": `INSERT INTO delegation_evidence_presence_v1(message_id,digest) VALUES('result',printf('%064d',0)); DELETE FROM delegation_exact_views_v1 WHERE message_id='result'; DELETE FROM delegation_exact_presence_v1 WHERE message_id='result'`,
			}[mutation]
			if query != "" {
				if mutation == "child" {
					_, err = s.db.Exec(query, child)
				} else {
					_, err = s.db.Exec(query)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			err = validateExactDelegation(t.Context(), s.db, ref)
			if (err == nil) != (mutation == "none") {
				t.Fatalf("mutation %s validation: %v", mutation, err)
			}
			_, present, snapshotErr := s.SnapshotExactDelegationIfPresent(t.Context(), "s", root, "result")
			if (mutation == "none" && (snapshotErr != nil || !present)) || (mutation != "none" && snapshotErr == nil) {
				t.Fatalf("mutation %s optional snapshot present=%v err=%v", mutation, present, snapshotErr)
			}
			bound := false
			readers := []domain.Actor{{SessionID: "s", ExecutionID: root, Agent: "root", Orchestrator: true}}
			err = s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Delegations: []ExactDelegationReference{ref}}, nil, false, "", readers, nil, func() error { bound = true; return nil })
			if (err == nil && bound) != (mutation == "none") {
				t.Fatalf("mutation %s admission bound=%v err=%v", mutation, bound, err)
			}
		})
	}
}
