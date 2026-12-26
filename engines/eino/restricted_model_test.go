package eino

import (
	"context"
	"errors"
	"testing"

	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestRestrictedRootAndChildReadmitEachCall(t *testing.T) {
	for _, child := range []bool{false, true} {
		t.Run(map[bool]string{false: "root", true: "child"}[child], func(t *testing.T) {
			current := &fallbackScript{}
			a := &Adapter{newModel: func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return current, nil }}
			allowed := true
			a.SetRestrictedModelAdmission(func(_ context.Context, p providers.Provider, _ string, _ bool, invoke func(providers.Provider, string) error) error {
				if !allowed {
					return errors.New("locality changed")
				}
				return invoke(p, "")
			})
			in := runInput{providerName: "p", modelID: "m", prov: providers.Provider{Name: "p"}, localOnly: true, rootLocal: true, isChild: child}
			g := a.fallbackModel(in, make(chan domain.TimelineEvent, 1), current)
			if _, err := g.Generate(t.Context(), []*schema.Message{schema.UserMessage("first")}); err != nil {
				t.Fatal(err)
			}
			allowed = false
			if _, err := g.Generate(t.Context(), []*schema.Message{schema.UserMessage("PRIVATE_SENTINEL")}); err == nil || current.calls.Load() != 1 {
				t.Fatalf("second call reached model: %v", err)
			}
		})
	}
}

func installTestRestrictedAdmission(a *Adapter) {
	a.SetRestrictedModelAdmission(func(_ context.Context, p providers.Provider, _ string, _ bool, invoke func(providers.Provider, string) error) error {
		return invoke(p, "")
	})
}

func TestRestrictedModelWithoutHostAdmissionFailsClosed(t *testing.T) {
	for _, child := range []bool{false, true} {
		current := &fallbackScript{}
		a := &Adapter{}
		in := runInput{providerName: "p", modelID: "m", localOnly: true, rootLocal: true, isChild: child}
		_, err := a.fallbackModel(in, make(chan domain.TimelineEvent, 1), current).Generate(t.Context(), []*schema.Message{schema.UserMessage("PRIVATE_SENTINEL")})
		if err == nil || current.calls.Load() != 0 {
			t.Fatalf("unadmitted call reached model: %v", err)
		}
	}
}

func TestRestrictedRootRechecksAfterToolInBothLoops(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			gen := &stepGen{}
			gen.next = func(_ int, _ []*schema.Message) *schema.Message { return toolCallMsg("private_tool", `{}`) }
			a := newBudgetAdapter(t, func(string) chatGenerator { return gen }, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetResolvedModelTier(func(providers.Provider, string) string { return "local" })
			allowed := true
			a.SetRestrictedModelAdmission(func(_ context.Context, p providers.Provider, _ string, _ bool, invoke func(providers.Provider, string) error) error {
				if !allowed {
					return errors.New("model locality changed")
				}
				return invoke(p, "")
			})
			a.toolProv = &liveProvider{ts: []domain.Tool{fnTool{name: "private_tool", fn: func(string) string { allowed = false; return "PRIVATE_SENTINEL" }}}}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "restricted-" + loop, Goal: "goal", Model: "prov/m1", LocalOnly: true}))
			if len(gen.calls) != 1 || allowed {
				t.Fatalf("private tool result reached a second call or tool did not run: %d calls, allowed=%v", len(gen.calls), allowed)
			}
		})
	}
}

func TestRestrictedChildRechecksAfterToolInBothLoops(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			researcher := snap.Agents["researcher"]
			researcher.Model, researcher.Tools, researcher.RequireToolUse = "", []string{"private_tool"}, false
			snap.Agents["researcher"] = researcher
			tool, args := "delegate_researcher", `{"task":"child work"}`
			if loop == LoopLegacy {
				tool, args = "delegate_agent", `{"agent":"researcher","task":"child work"}`
			}
			root := &routingGenerator{scripts: map[string][]fakeGenStep{"restricted root": {{toolCall: tool, args: args}, {content: "done"}}}}
			child := &stepGen{}
			child.next = func(_ int, _ []*schema.Message) *schema.Message { return toolCallMsg("private_tool", `{}`) }
			a := newADKDelegating(t, root, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetResolvedModelTier(func(providers.Provider, string) string { return "local" })
			a.SetModelProposalValidator(func(context.Context, string, domain.IntentModelProposal) error { return nil })
			a.newModel = func(_ context.Context, _ providers.Provider, _ string, id string) (chatGenerator, error) {
				if id == "child" {
					return child, nil
				}
				return root, nil
			}
			allowed := true
			a.SetRestrictedModelAdmission(func(_ context.Context, p providers.Provider, model string, _ bool, invoke func(providers.Provider, string) error) error {
				if model == "child" && !allowed {
					return errors.New("model locality changed")
				}
				return invoke(p, "")
			})
			a.toolProv = &liveProvider{ts: []domain.Tool{fnTool{name: "private_tool", fn: func(string) string { allowed = false; return "PRIVATE_SENTINEL" }}}}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "restricted-child-" + loop, Goal: "restricted root", Model: "prov/root", LocalOnly: true, ModelAssignments: []domain.IntentModelProposal{{Agent: "researcher", Model: "prov/child"}}}))
			if len(child.calls) != 1 || allowed {
				t.Fatalf("child private result reached a second call or tool did not run: %d calls, allowed=%v", len(child.calls), allowed)
			}
		})
	}
}
