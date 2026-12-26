package eino

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestParallelChildrenUseValidatedModels(t *testing.T) {
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Model = ""
	snap.Agents["researcher"] = researcher
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"route root":     {{toolCall: "delegate_researcher", args: `{"task":"research child"}`, extra: []fakeGenStep{{toolCall: "delegate_planner", args: `{"task":"plan child"}`}}}, {content: "done"}},
		"research child": {{content: "research finding"}}, "plan child": {{content: "plan finding"}},
	}}
	a := newADKDelegating(t, g, func() registry.Snapshot { return snap })
	a.SetParallelLimit(2)
	a.SetModelProposalValidator(func(context.Context, string, domain.IntentModelProposal) error { return nil })
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "route-models", Goal: "route root", Model: "prov/root", ModelAssignments: []domain.IntentModelProposal{
		{Agent: "researcher", Model: "prov/research", Reason: "SENTINEL_PRIVATE_GOAL"}, {Agent: "planner", Model: "prov/planner", Reason: "planning"},
	}}))
	found := map[string]string{}
	for _, ev := range events {
		if ev.ExecutionTelemetry != nil && strings.Contains(ev.ExecutionTelemetry.ModelReason, "SENTINEL_PRIVATE_GOAL") {
			t.Fatal("private analyst text leaked into execution telemetry")
		}
		if ev.Kind == domain.EventDelegationCompleted && ev.Delegation != nil && ev.Delegation.Handoff != nil {
			h := ev.Delegation.Handoff
			if strings.Contains(h.ModelReason, "SENTINEL_PRIVATE_GOAL") {
				t.Fatal("private analyst text leaked into handoff telemetry")
			}
			if h.Model != nil && h.ModelSource == "intent" && h.ModelReason != "" {
				found[ev.Delegation.ChildAgent] = *h.Model
			}
		}
	}
	if found["researcher"] != "prov/research" || found["planner"] != "prov/planner" {
		t.Fatalf("incorrect routing: %v", found)
	}
}

func TestChildModelPinAndRejectedProposal(t *testing.T) {
	d := delegateTool{ctx: t.Context(), adapter: &Adapter{modelProposalValidator: func(context.Context, string, domain.IntentModelProposal) error { return errors.New("denied") }}}
	in := runInput{agentName: "worker", assignments: []domain.IntentModelProposal{{Agent: "worker", Model: "p/assigned", Reason: "reason"}}}
	if got := d.chooseChildModel(&in, "p/pinned", ""); got != "p/pinned" || in.modelSource != "agent_pin" {
		t.Fatalf("pin: %q %+v", got, in)
	}
	if got := d.chooseChildModel(&in, "", ""); got != "" || in.modelSource != "fallback" {
		t.Fatalf("denied assignment: %q %+v", got, in)
	}
}

func TestRejectedAssignmentFallsBackBeforeChildInvocation(t *testing.T) {
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Model = ""
	snap.Agents["researcher"] = researcher
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"fallback root": {{toolCall: "delegate_researcher", args: `{"task":"child-task"}`}, {content: "done"}},
		"child-task":    {{content: "finding"}},
	}}
	a := newADKDelegating(t, g, func() registry.Snapshot { return snap })
	a.SetModelProposalValidator(func(context.Context, string, domain.IntentModelProposal) error { return errors.New("catalog changed") })
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "routing-fallback", Goal: "fallback root", Model: "prov/root", ModelAssignments: []domain.IntentModelProposal{{Agent: "researcher", Model: "prov/stale", Reason: "job"}}}))
	for _, event := range events {
		if event.Delegation != nil && event.Delegation.Handoff != nil {
			h := event.Delegation.Handoff
			if h.Model == nil || *h.Model != "prov/root" || h.ModelSource != "fallback" {
				t.Fatalf("fallback: %+v", h)
			}
			return
		}
	}
	t.Fatal("missing fallback handoff")
}

func TestProviderFingerprintChangeRejectedBeforeModelInvocation(t *testing.T) {
	g := &routingGenerator{}
	a := newADKDelegating(t, g, agentSnap)
	_, err := a.RunGoal(t.Context(), domain.GoalRequest{SessionID: "provider-changed", Goal: "goal", Model: "prov/m1", ProviderFingerprint: "previous-endpoint"})
	if err == nil || !strings.Contains(err.Error(), "changed during analysis") {
		t.Fatalf("changed provider accepted: %v", err)
	}
	if len(g.calls) != 0 {
		t.Fatal("provider called after endpoint change")
	}
}

func TestModelTierChangeRejectedBeforeModelInvocation(t *testing.T) {
	g := &routingGenerator{}
	a := newADKDelegating(t, g, agentSnap)
	a.SetResolvedCloudModel(func(providers.Provider, string) bool { return false })
	a.SetResolvedLocalModel(func(providers.Provider, string) bool { return true })
	_, err := a.RunGoal(t.Context(), domain.GoalRequest{SessionID: "tier-changed", Goal: "goal", Model: "prov/m1", BoundModelTier: "cloud"})
	if err == nil || !strings.Contains(err.Error(), "locality changed") {
		t.Fatalf("changed locality accepted: %v", err)
	}
	if len(g.calls) != 0 {
		t.Fatal("provider called after locality change")
	}
}

func TestInheritedChildHonorsRootAndCurrentTier(t *testing.T) {
	for _, tc := range []struct {
		root, child string
		allowed     bool
	}{
		{"unknown", "cloud", false}, {"local", "unknown", false}, {"unknown", "unknown", true}, {"local", "local", true},
	} {
		t.Run(tc.root+"-to-"+tc.child, func(t *testing.T) {
			snap := agentSnap()
			researcher := snap.Agents["researcher"]
			researcher.Model = ""
			snap.Agents["researcher"] = researcher
			g := &routingGenerator{scripts: map[string][]fakeGenStep{
				"changing root": {{toolCall: "delegate_researcher", args: `{"task":"child-task"}`}, {content: "done"}},
				"child-task":    {{content: "child result"}},
			}}
			a := newADKDelegating(t, g, func() registry.Snapshot { return snap })
			var calls atomic.Int32
			a.SetResolvedModelTier(func(providers.Provider, string) string {
				if calls.Add(1) == 1 {
					return tc.root
				}
				return tc.child
			})
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "tier-refresh", Goal: "changing root", Model: "prov/root", BoundModelTier: tc.root}))
			g.mu.Lock()
			defer g.mu.Unlock()
			invoked := false
			for marker := range g.calls {
				if strings.HasPrefix(marker, "child-task") {
					invoked = true
				}
			}
			if invoked != tc.allowed {
				t.Fatalf("child invoked=%t, want %t", invoked, tc.allowed)
			}
		})
	}
}
