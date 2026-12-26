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

func TestHandoffRoundCaptureLimitStopsInsteadOfUsingReceipt(t *testing.T) {
	t.Parallel()
	const sid = "round-capture-limit"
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
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	in := runInput{sessionID: sid, execID: root, historyPolicy: p}
	meta := &domain.DelegationResult{Completion: &domain.DelegationPayload{ExecutionID: child, CallID: "call", ChildAgent: "researcher"}}
	if got := a.approveDelegation(t.Context(), make(chan domain.TimelineEvent, 2), in, meta, domain.DelegationHandoff{}, "handoff", "receipt", "full answer"); got != "receipt" {
		t.Fatalf("approval failed: %s", got)
	}
	// A later source pushes the complete round over the capture bound.
	p.controlRoots = map[string]store.ControlHistoryReference{"large": {Bytes: handoffCandidateMaxBytes + 1}}
	ids := newMessageIDs()
	ids.recordResult("call", "handoff")
	tel := &executionTelemetry{a: a, in: in, st: &runState{ids: ids}}
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"}})
	if !errors.Is(err, errHandoffCandidateLimit) || !strings.Contains(err.Error(), "narrow the task") {
		t.Fatalf("capture limit did not stop with guidance: %v", err)
	}
	// A previously recorded source which can no longer be reconstructed must
	// also stop rather than letting the parent use the compact receipt.
	p.controlRoots = map[string]store.ControlHistoryReference{"missing": {MessageID: "missing", SessionID: sid, ExecutionID: root, Bytes: 1}}
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"}})
	if !errors.Is(err, errHandoffSourceUnavailable) || !strings.Contains(err.Error(), "review source access") {
		t.Fatalf("missing source did not stop with guidance: %v", err)
	}
	// A missing current attempt must not leave an approved compact-only view.
	p.controlRoots = nil
	attempt := "missing-attempt"
	tel.in.attemptID = &attempt
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"}})
	if !errors.Is(err, errHandoffIntentUnavailable) || !strings.Contains(err.Error(), "review saved research") {
		t.Fatalf("missing intent checkpoint did not stop with guidance: %v", err)
	}
	attempt = ""
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"}})
	if !errors.Is(err, errHandoffIntentUnavailable) {
		t.Fatalf("empty attempt did not stop: %v", err)
	}
	tel.in.attemptID = nil
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"}})
	if err == nil || !strings.Contains(err.Error(), "without an attempt checkpoint") {
		t.Fatalf("missing attempt pointer did not stop: %v", err)
	}
	// An invalid source root is not an optional capture failure: the parent
	// must not continue with a compact receipt when the full result exists.
	p.root.SessionID = "other-session"
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"}})
	if err == nil || !strings.Contains(err.Error(), "could not be captured") {
		t.Fatalf("invalid source root did not stop: %v", err)
	}
}
