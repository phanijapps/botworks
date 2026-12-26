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

type unavailableChildProvider struct {
	fakeProviderStore
	lookups atomic.Int32
}

func (p *unavailableChildProvider) ResolvedLookup(ctx context.Context, name string) (providers.Provider, string, error) {
	if name == "unavailable" {
		p.lookups.Add(1)
		return providers.Provider{}, "", errors.New("credential unavailable")
	}
	return p.fakeProviderStore.ResolvedLookup(ctx, name)
}

func TestDelegationChecksAdmissionBeforeResolvingModel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		outcome string
		allow   []string
		lookups int32
	}{
		{"BLOCKED", []string{}, 0},
		{"FAILED", nil, 1},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			const sid = "admission-order"
			snap := agentSnap()
			child := snap.Agents["researcher"]
			child.Tools, child.RequireToolUse, child.Model = tc.allow, true, "unavailable/m1"
			snap.Agents["researcher"] = child
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid: {{toolCall: "delegate_researcher", args: `{"task":"child-task try"}`}, {content: "parent done"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			prov := &unavailableChildProvider{}
			a.provStore = prov
			var complete *domain.DelegationPayload
			for _, ev := range drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"})) {
				if ev.Kind == domain.EventDelegationCompleted {
					complete = ev.Delegation
				}
			}
			if prov.lookups.Load() != tc.lookups || gen.callCount() != 2 {
				t.Fatalf("expected %d child lookups and no child model calls, got %d lookups and %d total model calls", tc.lookups, prov.lookups.Load(), gen.callCount())
			}
			if complete == nil || complete.Handoff == nil || complete.Handoff.Outcome != tc.outcome || complete.Handoff.Model != nil {
				t.Fatalf("expected a %s handoff with no observed model: %+v", tc.outcome, complete)
			}
			status, reason, err := a.st.ExecutionResult(complete.ExecutionID)
			if err != nil || status != "failed" || (tc.outcome == "FAILED" && !strings.Contains(reason, "credential unavailable")) {
				t.Fatalf("incorrect durable child termination: %q %q %v", status, reason, err)
			}
		})
	}
}
