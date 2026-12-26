package eino

import (
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestDelegationObservedFinishReason(t *testing.T) {
	var reason string
	in := runInput{finishReason: &reason}
	recordFinishReason(in, &schema.Message{ResponseMeta: &schema.ResponseMeta{FinishReason: "length"}})
	handoff, _ := delegationView("", "", &domain.DelegationResult{Status: "completed", FinishReason: reason}, 1024)
	if handoff.FinishReason != "length" {
		t.Fatalf("lost provider finish reason: %+v", handoff)
	}
	if got := childOutcome("completed", in); got != "UNVERIFIED" {
		t.Fatalf("truncated answer reported as %s", got)
	}
}

func TestRequiredCapabilitiesAdmissionAndEvidence(t *testing.T) {
	c := newRequiredCapabilities([][]string{{"search_a", "search_b"}, {"read_source"}})
	if c.available(map[string]bool{"clock": true, "read_source": true}) {
		t.Fatal("unrelated tool satisfied search capability")
	}
	if !c.available(map[string]bool{"search_b": true, "read_source": true}) {
		t.Fatal("available alternatives were not recognized")
	}
	c.record("clock")
	c.record("read_source")
	if got := childOutcome("completed", runInput{capabilities: c}); got != "UNVERIFIED" {
		t.Fatalf("unsupported success: %s", got)
	}
	c.record("search_a")
	if got := childOutcome("completed", runInput{capabilities: c}); got != "SUCCEEDED" {
		t.Fatalf("expected completed tool requirements: %s", got)
	}
}

func TestRequiredCapabilitiesRejectDeniedInventoryBeforeModel(t *testing.T) {
	snap := agentSnap()
	child := snap.Agents["researcher"]
	child.Tools = []string{}
	child.RequiredToolGroups = [][]string{{"karta_fetch_url"}}
	snap.Agents["researcher"] = child
	gen := &toolsGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"required-capability": {{toolCall: "delegate_researcher", args: `{"task":"child-task"}`}, {content: "parent done"}},
		"child-task":          {{content: "should not run"}},
	}}}
	a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "required-capability", Goal: "required-capability", Model: "prov/m1"}))
	if len(gen.tools) != 2 {
		t.Fatalf("denied child invoked model: %d calls", len(gen.tools))
	}
	for _, ev := range events {
		if ev.Delegation != nil && ev.Delegation.Handoff != nil && ev.Delegation.Handoff.Outcome == "BLOCKED" {
			return
		}
	}
	t.Fatal("missing blocked handoff")
}

func TestRequiredSearchCapabilityUsesActualApprovedToolCalls(t *testing.T) {
	for _, tc := range []struct{ name, call, outcome string }{{"search", "fake_search", "SUCCEEDED"}, {"unrelated", "clock", "UNVERIFIED"}} {
		t.Run(tc.name, func(t *testing.T) {
			snap := agentSnap()
			child := snap.Agents["researcher"]
			child.Tools = []string{"fake_search", "clock"}
			child.RequiredToolGroups = [][]string{{"fake_search"}}
			snap.Agents["researcher"] = child
			gen := &toolsGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"required-search": {{toolCall: "delegate_researcher", args: `{"task":"child-task"}`}, {content: "parent done"}},
				"child-task":      {{toolCall: tc.call, args: `{}`}, {content: "source report"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "fake_search", out: "fake official source"}, namedTool{name: "clock", out: "time"}}}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "required-search", Goal: "required-search", Model: "prov/m1"}))
			for _, event := range events {
				if event.Delegation != nil && event.Delegation.Handoff != nil {
					if event.Delegation.Handoff.Outcome != tc.outcome {
						t.Fatalf("got %s, want %s", event.Delegation.Handoff.Outcome, tc.outcome)
					}
					return
				}
			}
			t.Fatal("no child handoff")
		})
	}
}
