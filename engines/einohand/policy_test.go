package einohand

import (
	"context"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"

	"github.com/cloudwego/eino/components/model"
)

// recordingPolicy is a second context policy for the seam's tests.
type recordingPolicy struct {
	calls int
	last  compaction.Request
}

func (p *recordingPolicy) Check(r compaction.Request) error {
	p.calls++
	p.last = r
	return nil
}

// TestContextPolicySeam (37): before every send the loop asks the run's
// context policy — the input guard unless the composition root maps the
// model to another. The default refuses an oversized request before the
// provider is called; a mapped policy decides instead.
func TestContextPolicySeam(t *testing.T) {
	// the default: a one-byte ceiling refuses before the model is asked
	h := newHarness(t, scriptStep{text: "never reached"})
	h.budget = func(_, _ string) int { return 1 }
	ch, err := h.run(context.Background(), "write the report")
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	h.model.mu.Lock()
	calls := h.model.calls
	h.model.mu.Unlock()
	if calls != 0 {
		t.Fatalf("the model was asked %d time(s) under a one-byte ceiling", calls)
	}
	var refused string
	for _, ev := range events {
		if ev.Kind == domain.EventAgentStep && strings.HasPrefix(ev.Text, "engine: model input budget exceeded") {
			refused = ev.Text
		}
	}
	if refused == "" {
		t.Fatalf("no refusal among the events: %+v", events)
	}

	// the same ceiling, a policy mapped to the model that lets it through
	loose := &recordingPolicy{}
	h2 := newHarness(t, scriptStep{text: "all done"})
	h2.budget = func(_, _ string) int { return 1 }
	mapped := compaction.NewPolicies(compaction.InputGuard{}) // the root's mapping: the pair must reach it
	mapped.Set("fake/m", loose)
	h2.policyFor = mapped.For
	ch, err = h2.run(context.Background(), "write the report")
	if err != nil {
		t.Fatal(err)
	}
	events = drain(t, ch)
	if last := events[len(events)-1]; last.Kind != domain.EventSession || last.Text != "run completed" {
		t.Fatalf("last event = %s %q", last.Kind, last.Text)
	}
	if loose.calls == 0 || loose.last.Model != "m" || loose.last.Limit != 1 || loose.last.Bytes <= 0 {
		t.Fatalf("the mapped policy was not asked as measured: %+v", loose)
	}
	for _, ev := range events {
		if ev.Kind == domain.EventAgentStep && strings.HasPrefix(ev.Text, "engine: model input budget exceeded") {
			t.Fatalf("the default guard refused a mapped model: %q", ev.Text)
		}
	}
}

// TestContextPolicySeamCoversTheToolFreeRequests (37, round 1): the
// checkpoint and the final answer ask the policy too — a one-step run with
// a mapped policy that lets everything through asks it three times.
func TestContextPolicySeamCoversTheToolFreeRequests(t *testing.T) {
	loose := &recordingPolicy{}
	sh := &scriptShell{}
	// the harness's scripted model; the engine is built here so the seam's
	// two deps can be set directly
	h := newHarness(t, toolStep("c1", "echo one"), scriptStep{text: `{"decision":"finish"}`}, scriptStep{text: "the answer"})
	h.engine = New(Deps{
		Providers: fakeProviders{}, Store: h.st, MaxSteps: 1, Tools: fakeProvider{tools: []domain.Tool{sh}},
		InputBudget:      func(_, _ string) int { return 1 },
		ContextPolicyFor: func(_, _ string) compaction.ContextPolicy { return loose },
		NewModel: func(context.Context, providers.Provider, string, string) (model.ToolCallingChatModel, error) {
			return h.model, nil
		},
	})
	terminal, _ := runToEnd(t, h)
	if terminal != "run completed" {
		t.Fatalf("terminal = %q", terminal)
	}
	if loose.calls != 3 { // the step, the checkpoint, the final answer
		t.Fatalf("the policy was asked %d time(s), want 3", loose.calls)
	}
}
