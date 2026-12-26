package eino

import (
	"strings"
	"testing"

	"zbot/zh/domain"
)

// The default work-count limits are derived, documented and bounded; they are
// not elapsed-time limits. An explicitly requested model-call limit caps them.
func TestBudgetForDerivesDocumentedCeilings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ maxSteps, soft, hard, steps int }{
		{0, MaxSteps, 2 * MaxSteps, 5 * MaxSteps},  // defaults: 24 / 48 / 120
		{24, MaxSteps, 2 * MaxSteps, 5 * MaxSteps}, // an explicit step equal to the default changes nothing
		{1, 1, 2, 5}, // the smallest step budget still allows the documented extensions
	} {
		soft, hard, steps := budgetFor(tc.maxSteps)
		if soft != tc.soft || hard != tc.hard || steps != tc.steps {
			t.Fatalf("budgetFor(%d) = %d/%d/%d; want %d/%d/%d", tc.maxSteps, soft, hard, steps, tc.soft, tc.hard, tc.steps)
		}
	}
}

// An explicit model-call limit ends the legacy loop at exactly that many
// calls with a truthful reason, and the work already done stays on the record.
func TestLegacyStepBoundHonorsExplicitModelCallLimit(t *testing.T) {
	t.Parallel()
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: scripts()}}
	gen.scripts = map[string][]fakeGenStep{"legacy-bound": {{toolCall: "clock.now", args: `{"n":1}`}}}
	a := newADKDelegating(t, gen, nil)
	if err := a.SetLoop(LoopLegacy); err != nil {
		t.Fatal(err)
	}
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "legacy-bound", Goal: "legacy-bound goal", Model: "prov/m1", Budget: domain.GoalExecutionBudget{MaxModelCalls: 3}}))
	if n := gen.callCount(); n != 3 {
		t.Fatalf("the explicit limit is 3 model calls, got %d", n)
	}
	if last := events[len(events)-1]; !strings.Contains(last.Text, "step bound reached") {
		t.Fatalf("the step bound must be the last event: %+v", last)
	}
	if _, _, status, _ := a.st.ExecutionUsage(events[0].ExecutionID); status != "failed" {
		t.Fatalf("status %s, want failed: a limit is a truthful stop, not a completion", status)
	}
	var reason string
	for _, ev := range events {
		if ev.ExecutionTelemetry != nil && ev.ExecutionTelemetry.TerminationReason != "" {
			reason = ev.ExecutionTelemetry.TerminationReason
		}
	}
	if reason != "model_call_limit" {
		t.Fatalf("termination reason %q; want the explicit model_call_limit, distinct from the default ceiling", reason)
	}
	msgs, _ := a.st.Replay("legacy-bound", 0, 100)
	var assistant, tool int
	for _, m := range msgs {
		switch m.Role {
		case "assistant":
			assistant++
		case "tool":
			tool++
		}
	}
	if assistant < 3 || tool < 3 {
		t.Fatalf("partial work must be retained: %d assistant and %d tool rows", assistant, tool)
	}
}
