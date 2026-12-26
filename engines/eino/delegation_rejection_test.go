package eino

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// rejectedChildGen answers the ROOT normally but rejects every CHILD model
// call with Z.ai's content-safety 400 — the shape of the 2026-12-01 incident.
type rejectedChildGen struct {
	scriptedGen
	childCalls int
}

const zaiRefusal = "System detected potentially unsafe or sensitive content in input or generation. Please avoid using prompts that may generate sensitive content."

func (g *rejectedChildGen) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	// The child's first user message is its TASK BRIEF (the agent's prompt +
	// "child-task …"); the root's is the goal, which equals the session id.
	for _, m := range msgs {
		if m.Role == schema.User && strings.Contains(m.Content, "child-task") {
			g.childCalls++
			return nil, &providers.Failure{Reason: providers.ReasonRejected, Status: 400, Err: errors.New("provider rejected the request: " + zaiRefusal)}
		}
	}
	return g.scriptedGen.Generate(ctx, msgs, opts...)
}

// TestDelegationProviderRejectionIsGuidanceNotARetry: when a child fails
// because the PROVIDER REFUSED its request, the FAILED handoff the parent
// reads must carry the refusal and tell it not to resend the same brief.
// This is the gap that let the parent re-delegate identical text on
// 2026-12-01 and burn its budget on a guaranteed second refusal.
func TestDelegationProviderRejectionIsGuidanceNotARetry(t *testing.T) {
	t.Parallel()
	const sid = "delegation-rejected"
	gen := &rejectedChildGen{scriptedGen: scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		sid: {{toolCall: "delegate_researcher", args: `{"task":"child-task verify claims"}`}, {content: "root done"}},
	}}}}
	a := newADKDelegating(t, gen, agentSnap)
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))

	// The child was attempted once and refused; the root completed.
	if gen.childCalls != 1 {
		t.Fatalf("child model calls = %d, want 1 (no automatic retry)", gen.childCalls)
	}
	if !strings.Contains(events[len(events)-1].Text, "run completed") {
		t.Fatalf("root did not complete: %+v", events[len(events)-1])
	}
	// The fold-back the PARENT READ is the approved projection of the
	// delegate row (the audit row keeps the raw error for the Timeline).
	var handoff string
	for _, r := range toolRows(t, a, sid) {
		if view, found, _ := a.st.DelegationView(r.ID); found {
			handoff = view
		}
	}
	if !strings.Contains(handoff, `"status":"FAILED"`) {
		t.Fatalf("handoff the parent reads is not FAILED: %q", handoff)
	}
	for _, want := range []string{"refused", "not a transient error", "do not re-send the same brief", "Rephrase"} {
		if !strings.Contains(handoff, want) {
			t.Fatalf("handoff lacks guidance %q: %q", want, handoff)
		}
	}
	// The provider's own message reached the parent (the only thing that
	// lets it tell a content refusal from a malformed request).
	if !strings.Contains(handoff, "unsafe or sensitive") {
		t.Fatalf("provider message did not reach the parent: %q", handoff)
	}
	_ = registry.HookSpec{}
}

// TestEveryChildReceivesTheMethodFragment: the working method is appended
// to whatever agent body a child runs with — it is not opt-in per agent.
func TestEveryChildReceivesTheMethodFragment(t *testing.T) {
	t.Parallel()
	const sid = "child-method"
	snap := agentSnap()
	snap.Prompts = map[string]registry.Prompt{"method": {Raw: "## Method\n\nCompose programs over tools."}}
	var childPrompt string
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		sid:          {{toolCall: "delegate_researcher", args: `{"task":"child-task x"}`}, {content: "root done"}},
		"child-task": {{content: "child done"}},
	}}}
	a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
	for _, call := range gen.calls {
		for _, m := range call {
			if m.Role == schema.System && strings.Contains(m.Content, "You research.") {
				childPrompt = m.Content
			}
		}
	}
	if !strings.Contains(childPrompt, "## Method") || !strings.Contains(childPrompt, "Compose programs over tools.") {
		t.Fatalf("child system prompt lacks the method fragment:\n%s", childPrompt)
	}
	if strings.Index(childPrompt, "You research.") > strings.Index(childPrompt, "## Method") {
		t.Fatal("method must follow the agent body")
	}
}
