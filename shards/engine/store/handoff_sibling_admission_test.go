package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"zbot/zh/domain"
)

func TestSiblingHandoffsRequireCompleteCheckpointedAdmission(t *testing.T) {
	for _, mode := range []string{"valid", "clear", "missing manifest", "changed manifest", "missing round marker", "missing selection", "missing selection marker", "missing selection records", "missing exact and marker", "wrong call", "no checkpoint requirement", "atomic failure", "transaction unavailable", "candidate changed before finalize", "invalid manifest", "duplicate occurrence"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := rootMCPFixture(t)
			if _, err := s.db.Exec(`DELETE FROM messages WHERE id='mcp-result'`); err != nil {
				t.Fatal(err)
			}
			calls := `[{"id":"call-a","function":{"name":"delegate_worker","arguments":"{}"}},{"id":"call-b","function":{"name":"delegate_worker","arguments":"{}"}}]`
			if _, err := s.AppendToolIntent(Message{ID: "intent", SessionID: "research", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: calls}, attempt.AttemptID); err != nil {
				t.Fatal(err)
			}
			children := make([]string, 2)
			var firstResultSeq int64
			for i, suffix := range []string{"a", "b"} {
				child, err := s.CreateAuditedChildExecution("research", root, "worker", root, attempt.AttemptID)
				if err != nil {
					t.Fatal(err)
				}
				children[i] = child
				payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call-" + suffix}})
				if err != nil {
					t.Fatal(err)
				}
				if err = s.AppendEvent(Event{ID: "start-" + suffix, SessionID: "research", ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
					t.Fatal(err)
				}
				row, err := s.Append(Message{ID: "result-" + suffix, SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "delegate_worker", ToolCallID: "call-" + suffix, Content: "full-" + suffix})
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					firstResultSeq = row.Seq
				}
			}
			checkpoint, err := s.SnapshotHandoffIntentCheckpoint(t.Context(), "research", attempt.AttemptID)
			if err != nil {
				t.Fatal(err)
			}
			earlyCheckpoint := checkpoint
			earlyCheckpoint.ThroughSeq = firstResultSeq
			var refs []HandoffManifestReference
			for i, suffix := range []string{"a", "b"} {
				payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": children[i], "call_id": "call-" + suffix}})
				if err != nil {
					t.Fatal(err)
				}
				manifest := HandoffEvidenceManifest{Sources: HandoffEvidenceSources{SessionID: "research", RootID: root}, Intents: &earlyCheckpoint}
				completion := Event{ID: "done-" + suffix, SessionID: "research", ExecutionID: children[i], Kind: "delegation_completed", Payload: string(payload)}
				if err = s.SaveExactDelegationWithEvidence("result-"+suffix, "research", root, children[i], "compact", "full-"+suffix, true, completion, manifest); err != nil {
					t.Fatal(err)
				}
				ref, _, err := s.SnapshotHandoffManifest(t.Context(), "research", root, "result-"+suffix)
				if err != nil {
					t.Fatal(err)
				}
				refs = append(refs, ref)
			}
			candidate := HandoffEvidenceManifest{Sources: HandoffEvidenceSources{SessionID: "research", RootID: root}, Intents: &checkpoint}
			if mode == "invalid manifest" || mode == "duplicate occurrence" {
				if mode == "invalid manifest" {
					candidate.Sources.SessionID = ""
				} else {
					refs[1] = refs[0]
				}
				_, err := s.FinalizeHandoffRound(t.Context(), refs, candidate)
				if !errors.Is(err, ErrHandoffRoundChanged) {
					t.Fatalf("invalid round was not classified as unsafe: %v", err)
				}
				return
			}
			if mode == "transaction unavailable" {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				_, err := s.FinalizeHandoffRound(ctx, refs, candidate)
				if !errors.Is(err, ErrHandoffRoundPersistence) || !errors.Is(err, context.Canceled) {
					t.Fatalf("transaction failure not identified: %v", err)
				}
				return
			}
			if mode == "candidate changed before finalize" {
				if _, err := s.db.Exec(`UPDATE delegation_evidence_manifests_v1 SET digest=printf('%064d',0) WHERE message_id='result-a'`); err != nil {
					t.Fatal(err)
				}
				_, err := s.FinalizeHandoffRound(t.Context(), refs, candidate)
				if !errors.Is(err, ErrHandoffRoundChanged) {
					t.Fatalf("changed candidate was not identified: %v", err)
				}
				return
			}
			if mode == "atomic failure" {
				if _, err := s.db.Exec(`CREATE TRIGGER reject_second_round BEFORE INSERT ON delegation_round_manifest_v1 WHEN NEW.message_id='result-b' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
					t.Fatal(err)
				}
			}
			final, err := s.FinalizeHandoffRound(t.Context(), refs, candidate)
			if mode == "atomic failure" {
				if err == nil {
					t.Fatal("failed round marker was accepted")
				}
				for _, ref := range refs {
					got, _, err := s.SnapshotHandoffManifest(t.Context(), "research", root, ref.Delegation.MessageID)
					if err != nil || got != ref {
						t.Fatalf("partial round committed: %+v %v", got, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if final[0].Digest == refs[0].Digest {
				t.Fatal("round finalization did not replace the incomplete checkpoint")
			}
			if _, err = s.FinalizeHandoffRound(t.Context(), final, candidate); err == nil {
				t.Fatal("finalized round was overwritten")
			}
			refs = final
			if err = s.RecordFullHandoffSelections(t.Context(), "research", root, refs); err != nil {
				t.Fatal(err)
			}
			if err = s.RecordFullHandoffSelections(t.Context(), "research", root, refs); err != nil {
				t.Fatalf("idempotent selection failed: %v", err)
			}
			if mode == "clear" {
				if _, err := s.EnsureSession("other", "research"); err != nil {
					t.Fatal(err)
				}
				if _, err := s.db.Exec(`INSERT INTO delegation_full_selection_counts_v1(session_id,count) VALUES('other',7)`); err != nil {
					t.Fatal(err)
				}
				if err := s.ClearSession("research"); err != nil {
					t.Fatal(err)
				}
				selected, err := s.FullHandoffSelections(t.Context(), "research", root)
				if err != nil || len(selected) != 0 {
					t.Fatalf("cleared session kept selections: %v", err)
				}
				if err := s.RecordFullHandoffSelections(t.Context(), "research", root, refs); err == nil {
					t.Fatal("cleared handoff was selected again")
				}
				var other int
				if err := s.db.QueryRow(`SELECT count FROM delegation_full_selection_counts_v1 WHERE session_id='other'`).Scan(&other); err != nil || other != 7 {
					t.Fatalf("clear changed another session: %d %v", other, err)
				}
				if _, err := s.Append(Message{ID: "after-clear", SessionID: "research", ExecutionID: root, Role: "user", Content: "new research"}); err != nil {
					t.Fatal(err)
				}
				return
			}
			native := NativeSourceHistory{Delegations: []ExactDelegationReference{refs[0].Delegation, refs[1].Delegation}, HandoffManifests: refs, RequireHandoffCheckpoints: true}
			switch mode {
			case "missing manifest":
				native.HandoffManifests = refs[:1]
			case "changed manifest":
				if _, err := s.db.Exec(`UPDATE delegation_evidence_manifests_v1 SET manifest='{}' WHERE message_id='result-b'`); err != nil {
					t.Fatal(err)
				}
			case "missing round marker":
				if _, err := s.db.Exec(`DELETE FROM delegation_round_manifest_v1 WHERE message_id='result-b'`); err != nil {
					t.Fatal(err)
				}
				if _, err := s.FinalizeHandoffRound(t.Context(), refs, candidate); err == nil {
					t.Fatal("accepted a finalized round with its marker removed")
				}
			case "missing selection":
				if _, err := s.db.Exec(`DELETE FROM delegation_full_selections_v1 WHERE message_id='result-b'`); err != nil {
					t.Fatal(err)
				}
			case "missing selection marker":
				if _, err := s.db.Exec(`DELETE FROM delegation_full_selection_markers_v1 WHERE message_id='result-b'`); err != nil {
					t.Fatal(err)
				}
			case "missing selection records":
				if _, err := s.db.Exec(`DELETE FROM delegation_full_selections_v1 WHERE session_id='research'; DELETE FROM delegation_full_selection_markers_v1 WHERE session_id='research'; DELETE FROM delegation_full_selection_counts_v1 WHERE session_id='research'`); err != nil {
					t.Fatal(err)
				}
			case "missing exact and marker":
				if _, err := s.db.Exec(`DELETE FROM delegation_exact_views_v1 WHERE message_id='result-b'; DELETE FROM delegation_exact_presence_v1 WHERE message_id='result-b'`); err != nil {
					t.Fatal(err)
				}
			case "wrong call":
				native.Delegations[1].CallID = "other"
			case "no checkpoint requirement":
				native.RequireHandoffCheckpoints = false
			}
			selected, selectionErr := s.FullHandoffSelections(t.Context(), "research", root)
			selectionBroken := mode == "missing selection" || mode == "missing selection marker" || mode == "missing selection records" || mode == "missing exact and marker" || mode == "changed manifest" || mode == "missing round marker"
			if (selectionErr != nil) != selectionBroken || (selectionErr == nil && len(selected) != 2) {
				t.Fatalf("mode=%s selections=%d err=%v", mode, len(selected), selectionErr)
			}
			if mode == "missing selection" || mode == "missing selection marker" || mode == "missing selection records" || mode == "missing exact and marker" {
				return
			}
			readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root", Orchestrator: true}}
			bound := false
			err = s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, native, nil, false, attempt.AttemptID, readers, nil, func() error { bound = true; return nil })
			if (err == nil && bound) != (mode == "valid") {
				t.Fatalf("mode=%s bound=%t err=%v", mode, bound, err)
			}
		})
	}
}
