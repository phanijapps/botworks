package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestEmptyHandoffEvidenceHonorsCancellation(t *testing.T) {
	t.Parallel()
	s, ref, _ := controlFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.SnapshotHandoffEvidence(ctx, HandoffEvidenceSources{SessionID: ref.SessionID, RootID: ref.ExecutionID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled empty snapshot returned %v", err)
	}
}

func TestSnapshotHandoffEvidencePreservesApprovedSource(t *testing.T) {
	t.Parallel()
	s, ref, args := controlFixture(t)
	saved, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello")
	if err != nil {
		t.Fatal(err)
	}
	sources := HandoffEvidenceSources{SessionID: ref.SessionID, RootID: ref.ExecutionID, Controls: []ControlHistoryReference{saved}}
	views, err := s.SnapshotHandoffEvidence(t.Context(), sources)
	if err != nil || len(views) != 1 || views[0] != (HandoffEvidenceView{Kind: "control", MessageID: ref.MessageID, Text: "hello"}) {
		t.Fatalf("handoff evidence: %+v, %v", views, err)
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='HELLO' WHERE message_id=?`, ref.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SnapshotHandoffEvidence(t.Context(), sources); err == nil {
		t.Fatal("accepted changed approved evidence")
	}
}

func TestSnapshotHandoffEvidenceRejectsWrongRootAndDuplicate(t *testing.T) {
	t.Parallel()
	s, ref, args := controlFixture(t)
	saved, err := s.SaveRootControlHistory(t.Context(), ref, args, "hello")
	if err != nil {
		t.Fatal(err)
	}
	sources := HandoffEvidenceSources{SessionID: ref.SessionID, RootID: "other", Controls: []ControlHistoryReference{saved}}
	if _, err = s.SnapshotHandoffEvidence(t.Context(), sources); err == nil {
		t.Fatal("accepted a different root")
	}
	sources.RootID = ref.ExecutionID
	sources.Controls = append(sources.Controls, saved)
	if _, err = s.SnapshotHandoffEvidence(t.Context(), sources); err == nil {
		t.Fatal("accepted a duplicate occurrence")
	}
}

func TestSnapshotHandoffEvidenceIdentifiesRefusal(t *testing.T) {
	t.Parallel()
	s, root, ref, args := childControlFixture(t)
	ref.Class = "echo"
	if err := s.SaveChildControlRefusal(t.Context(), root, ref, args); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), ref.SessionID, root, 100, 10000)
	if err != nil || len(snapshot.ChildControls) != 1 {
		t.Fatalf("child snapshot: %v", err)
	}
	views, err := s.SnapshotHandoffEvidence(t.Context(), HandoffEvidenceSources{SessionID: ref.SessionID, RootID: root, ChildControls: snapshot.ChildControls})
	if err != nil || len(views) != 1 || !views[0].Failed || views[0].Text != ControlRefusal {
		t.Fatalf("refusal evidence: %+v, %v", views, err)
	}
}

func TestSnapshotHandoffEvidenceDistinguishesWardFailure(t *testing.T) {
	t.Parallel()
	s, root, child := childMCPFixture(t)
	if err := s.SetSessionWard("research", "notes"); err != nil {
		t.Fatal(err)
	}
	guard := func(prepare, commit func() error) error {
		if err := prepare(); err != nil {
			return err
		}
		return commit()
	}
	var occurrences []WardReadOccurrence
	for _, name := range []string{"success", "failure"} {
		args := `{"path":"source.md"}`
		calls, err := json.Marshal([]any{map[string]any{"id": name, "function": map[string]string{"name": "read", "arguments": args}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Append(Message{ID: name + "-intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: string(calls)}); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Append(Message{ID: name + "-result", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "read", ToolCallID: name}); err != nil {
			t.Fatal(err)
		}
		failed := name == "failure"
		view := "approved source"
		if failed {
			view = WardReadFailure
		}
		ref := WardReadHistoryReference{MessageID: name + "-result", SessionID: "research", RootID: root, ExecutionID: root, Agent: "root", AttemptID: child.AttemptID, Failed: failed, Ward: domain.WardSourceIdentity{Ward: "notes", Token: strings.Repeat("a", 64), Policy: strings.Repeat("b", 64)}}
		saved, err := s.SaveWardReadHistory(t.Context(), ref, args, view, guard)
		if err != nil {
			t.Fatal(err)
		}
		occurrences = append(occurrences, WardReadOccurrence{Reference: saved})
	}
	views, err := s.SnapshotHandoffEvidence(t.Context(), HandoffEvidenceSources{SessionID: "research", RootID: root, WardReads: occurrences})
	if err != nil || len(views) != 2 || !views[0].Failed || views[0].Text != WardReadFailure || views[1].Failed || views[1].Text != "approved source" {
		t.Fatalf("ward evidence: %+v, %v", views, err)
	}
}
