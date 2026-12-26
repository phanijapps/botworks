package store

import (
	"encoding/json"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestHandoffRefusalRequiresAdmittedReceipt(t *testing.T) {
	t.Parallel()
	ref := ControlRefusalReference{MessageID: "refusal", SessionID: "session", ExecutionID: "root", Tool: "echo"}
	sources := HandoffEvidenceSources{ControlRefusals: []ControlRefusalReference{ref}}
	if err := validateManifestSources(sources, nil, nil, nil, NativeSourceHistory{}); err == nil {
		t.Fatal("unadmitted refusal was accepted")
	}
	if err := validateManifestSources(sources, nil, nil, nil, NativeSourceHistory{ControlRefusals: []ControlRefusalReference{ref}}); err != nil {
		t.Fatalf("admitted refusal was rejected: %v", err)
	}
	changed := ref
	changed.Tool = "clock.now"
	if err := validateManifestSources(sources, nil, nil, nil, NativeSourceHistory{ControlRefusals: []ControlRefusalReference{changed}}); err == nil {
		t.Fatal("changed refusal identity was accepted")
	}
}

func TestHandoffManifestAtomicAndOccurrenceBound(t *testing.T) {
	for _, mutation := range []string{"none", "manifest", "marker", "oversized digest", "missing manifest", "missing marker", "failed insert"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, source, args := controlFixture(t)
			saved, err := s.SaveRootControlHistory(t.Context(), source, args, "hello")
			if err != nil {
				t.Fatal(err)
			}
			child, err := s.CreateChildExecution(source.SessionID, source.ExecutionID, "worker")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "result", SessionID: source.SessionID, ExecutionID: source.ExecutionID, Role: "tool", ToolName: "delegate_worker", ToolCallID: "call", Content: "complete"}); err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
			if err != nil {
				t.Fatal(err)
			}
			if err = s.AppendEvent(Event{ID: "start", SessionID: source.SessionID, ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
				t.Fatal(err)
			}
			completion := Event{ID: "done", SessionID: source.SessionID, ExecutionID: child, Kind: "delegation_completed", Payload: string(payload)}
			sources := HandoffEvidenceSources{SessionID: source.SessionID, RootID: source.ExecutionID, Controls: []ControlHistoryReference{saved}}
			views, err := s.SnapshotHandoffEvidence(t.Context(), sources)
			if err != nil {
				t.Fatal(err)
			}
			manifest := HandoffEvidenceManifest{Sources: sources, Views: views}
			if mutation == "failed insert" {
				if _, err = s.db.Exec(`CREATE TRIGGER reject_handoff_marker BEFORE INSERT ON delegation_evidence_presence_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
			}
			err = s.SaveExactDelegationWithEvidence("result", source.SessionID, source.ExecutionID, child, "compact", "complete", true, completion, manifest)
			if mutation == "failed insert" {
				if err == nil {
					t.Fatal("accepted failed marker insert")
				}
				var count int
				if err = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM delegation_exact_views_v1 WHERE message_id='result')+(SELECT COUNT(*) FROM timeline_events WHERE id='done')`).Scan(&count); err != nil || count != 0 {
					t.Fatalf("partial handoff committed: %d %v", count, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			query := map[string]string{
				"manifest":         `UPDATE delegation_evidence_manifests_v1 SET manifest='{}' WHERE message_id='result'`,
				"marker":           `UPDATE delegation_evidence_presence_v1 SET digest='changed' WHERE message_id='result'`,
				"oversized digest": `UPDATE delegation_evidence_manifests_v1 SET digest=printf('%065d',0) WHERE message_id='result'`,
				"missing manifest": `DELETE FROM delegation_evidence_manifests_v1 WHERE message_id='result'`,
				"missing marker":   `DELETE FROM delegation_evidence_presence_v1 WHERE message_id='result'`,
			}[mutation]
			if query != "" {
				if _, err = s.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			ref, got, err := s.SnapshotHandoffManifest(t.Context(), source.SessionID, source.ExecutionID, "result")
			if mutation != "none" {
				if err == nil {
					t.Fatalf("accepted %s", mutation)
				}
				return
			}
			if err != nil || ref.Delegation.ChildID != child || len(got.Views) != 1 || got.Views[0].Text != "hello" {
				t.Fatalf("manifest snapshot: %+v %+v %v", ref, got, err)
			}
			readers := []domain.Actor{{SessionID: source.SessionID, ExecutionID: source.ExecutionID, Agent: "root", Orchestrator: true}}
			admission := NativeSourceHistory{Delegations: []ExactDelegationReference{ref.Delegation}, HandoffManifests: []HandoffManifestReference{ref}, Controls: []ControlHistoryReference{saved}}
			bound := false
			admit := func() error {
				return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, admission, nil, false, source.AttemptID, readers, nil, func() error { bound = true; return nil })
			}
			if err = admit(); err != nil || !bound {
				t.Fatalf("valid manifest was not admitted: %v", err)
			}
			admission.RequireHandoffCheckpoints = true
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatal("checkpoint-required admission accepted a legacy candidate")
			}
			admission.RequireHandoffCheckpoints = false
			admission.Controls = nil
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatal("admitted manifest without its source")
			}
			admission.Controls = []ControlHistoryReference{saved}
			if _, err = s.db.Exec(`UPDATE delegation_evidence_presence_v1 SET digest='changed' WHERE message_id='result'`); err != nil {
				t.Fatal(err)
			}
			bound = false
			if err = admit(); err == nil || bound {
				t.Fatal("admitted a changed manifest")
			}
		})
	}
}

func TestHandoffManifestRejectsFabricatedViewAndOversizedMetadata(t *testing.T) {
	t.Parallel()
	s, ref, args := controlFixture(t)
	saved, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello")
	if err != nil {
		t.Fatal(err)
	}
	sources := HandoffEvidenceSources{SessionID: ref.SessionID, RootID: ref.ExecutionID, Controls: []ControlHistoryReference{saved}}
	views, err := s.SnapshotHandoffEvidence(t.Context(), sources)
	if err != nil {
		t.Fatal(err)
	}
	manifest := HandoffEvidenceManifest{Sources: sources, Views: views}
	manifest.Views[0].Text = "bogus"
	if err = validateHandoffManifest(manifest); err == nil {
		t.Fatal("accepted a fabricated view with a valid occurrence identity")
	}
	manifest.Views[0].Text = "hello"
	manifest.Sources.Controls[0].Agent = strings.Repeat("x", 65537)
	if err = validateHandoffManifest(manifest); err == nil {
		t.Fatal("accepted oversized nested metadata")
	}
}
