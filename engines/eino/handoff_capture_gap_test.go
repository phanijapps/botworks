package eino

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// A restored handoff whose evidence was never captured (no presence marker)
// is excluded from full delivery with the gap reported; its compact receipt
// stays as unverified history, so later rounds and follow-ups proceed. A
// captured manifest that went missing (marker present) is a gap that stops.
func TestHandoffRoundExcludesNeverCapturedEvidenceButStopsOnMissingManifest(t *testing.T) {
	t.Parallel()
	const sid = "capture-gap"
	a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateChildExecution(sid, root, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "handoff", SessionID: sid, ExecutionID: root, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "call", Content: "full answer"}); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child, "call_id": "call"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.st.AppendEvent(store.Event{ID: "start", SessionID: sid, ExecutionID: child, Kind: "delegation_started", Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	child2, err := a.st.CreateChildExecution(sid, root, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "handoff2", SessionID: sid, ExecutionID: root, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "call2", Content: "second answer"}); err != nil {
		t.Fatal(err)
	}
	payload2, err := json.Marshal(map[string]any{"delegation": map[string]string{"execution_id": child2, "call_id": "call2"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.st.AppendEvent(store.Event{ID: "start2", SessionID: sid, ExecutionID: child2, Kind: "delegation_started", Payload: string(payload2)}); err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	in := runInput{sessionID: sid, execID: root, historyPolicy: p}
	meta := &domain.DelegationResult{Completion: &domain.DelegationPayload{ExecutionID: child, CallID: "call", ChildAgent: "researcher"}}
	if got := a.approveDelegation(t.Context(), make(chan domain.TimelineEvent, 2), in, meta, domain.DelegationHandoff{}, "handoff", "receipt", "full answer"); got != "receipt" {
		t.Fatalf("approval failed: %s", got)
	}
	// On a follow-up the earlier handoff arrives through replay, not live
	// tracking: drop the live entry and restore it the way history does.
	p.mu.Lock()
	delete(p.delegations, "handoff")
	p.mu.Unlock()
	if err := a.restoreDelegation(t.Context(), in, "handoff"); err != nil {
		t.Fatal(err)
	}
	meta2 := &domain.DelegationResult{Completion: &domain.DelegationPayload{ExecutionID: child2, CallID: "call2", ChildAgent: "researcher"}}
	approvalEvents := make(chan domain.TimelineEvent, 4)
	if got := a.approveDelegation(t.Context(), approvalEvents, in, meta2, domain.DelegationHandoff{}, "handoff2", "second receipt", "second answer"); got != "second receipt" {
		t.Fatalf("second approval failed: %s", got)
	}
	for len(approvalEvents) > 0 {
		if ev := <-approvalEvents; strings.Contains(ev.Text, "could not be captured") {
			t.Fatalf("second capture failed: %s", ev.Text)
		}
	}
	// End the round at the capture bound (as the sibling limit test does), so
	// reaching it proves restored history was reconciled.
	p.controlRoots = map[string]store.ControlHistoryReference{"large": {Bytes: handoffCandidateMaxBytes + 1}}
	ids := newMessageIDs()
	ids.recordResult("call2", "handoff2")
	events := make(chan domain.TimelineEvent, 16)
	tel := &executionTelemetry{a: a, in: in, st: &runState{ids: ids}, events: events}
	// The current round carries the fresh delegation; restored history carries
	// the one whose capture failed. Restored entries are reconciled only when
	// the round has a delegation result.
	msgs := []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call2", Content: "second receipt"}}

	// Captured, then the manifest went missing: a gap that stops.
	if _, err = a.st.DB().Exec(`DELETE FROM delegation_evidence_manifests_v1 WHERE message_id='handoff'`); err != nil {
		t.Fatal(err)
	}
	if err = tel.finalizeReadyHandoffs(t.Context(), msgs); err == nil || !strings.Contains(err.Error(), "unavailable or changed") {
		t.Fatalf("a missing manifest must stop the round: %v", err)
	}

	// Never captured (no marker), in restored history: excluded and reported,
	// the round proceeds with the fresh handoff selected.
	if _, err = a.st.DB().Exec(`DELETE FROM delegation_evidence_presence_v1 WHERE message_id='handoff'`); err != nil {
		t.Fatal(err)
	}
	if err = tel.finalizeReadyHandoffs(t.Context(), msgs); !errors.Is(err, errHandoffCandidateLimit) {
		t.Fatalf("a never-captured restored handoff must not stop the round at restored history: %v", err)
	}
	var explained bool
	for len(events) > 0 {
		if ev := <-events; strings.Contains(ev.Text, "never captured") {
			explained = true
		}
	}
	if !explained {
		t.Fatal("the evidence gap must be reported")
	}
}
