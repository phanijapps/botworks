package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestGoalPlanDependencyGatesAndCancellation(t *testing.T) {
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("plan-dependencies", "research")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan domain.TimelineEvent, 32)
	p := newGoalPlanController(a, events, runInput{sessionID: "plan-dependencies", execID: root}, []domain.IntentPlanStep{
		{ID: "a", Task: "Find evidence"}, {ID: "b", Task: "Write", DependsOn: []string{"a"}, AcceptanceCriteria: []string{"Cite evidence"}},
	})
	if err := p.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.transition(t.Context(), "b", "running", "", "root"); err == nil || !strings.Contains(err.Error(), "awaits") {
		t.Fatalf("dependency must gate start: %v", err)
	}
	if err := p.transition(t.Context(), "a", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := p.transition(t.Context(), "a", "completed", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := p.transition(t.Context(), "b", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	p.cancelOutstanding(t.Context())
	if p.plan.Steps[0].Status != "completed" || p.plan.Steps[1].Status != "cancelled" || p.plan.Revision != 5 {
		t.Fatalf("incorrect terminal plan: %+v", p.plan)
	}
	rows, err := a.st.Events("plan-dependencies", "", 100)
	if err != nil || len(rows) != 5 || rows[len(rows)-1].Kind != string(domain.EventPlanStepCancelled) {
		t.Fatalf("plan history: %+v, %v", rows, err)
	}
}

func TestGoalPlanRunCancellationAndNextRunReset(t *testing.T) {
	gen := &gateGen{entered: make(chan struct{}), gate: make(chan struct{})}
	a := newADKDelegating(t, gen, nil)
	ch := mustRun(t, a, domain.GoalRequest{SessionID: "plan-cancel", Goal: "goal", Model: "prov/m1", PlanSteps: []domain.IntentPlanStep{{ID: "one", Task: "Work"}}})
	<-gen.entered
	if err := a.Cancel(context.Background(), "plan-cancel"); err != nil {
		t.Fatal(err)
	}
	close(gen.gate)
	drainEvents(t, ch)
	latest := func() domain.GoalPlan {
		t.Helper()
		event, err := a.st.LatestEventOfKind("plan-cancel", string(domain.EventPlanCreated), string(domain.EventPlanStepCancelled))
		if err != nil || event == nil {
			t.Fatalf("latest plan event: %v %v", event, err)
		}
		var payload domain.TimelineEvent
		if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil || payload.GoalPlan == nil {
			t.Fatalf("plan payload: %v %v", payload, err)
		}
		return payload.GoalPlan.Plan
	}
	if plan := latest(); len(plan.Steps) != 1 || plan.Steps[0].Status != "cancelled" {
		t.Fatalf("cancelled plan: %+v", plan)
	}
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "plan-cancel", Goal: "next goal", Model: "prov/m1"}))
	if plan := latest(); len(plan.Steps) != 0 {
		t.Fatalf("next unplanned run inherited an old plan: %+v", plan)
	}
}

func TestGoalPlanRootToolAndDelegation(t *testing.T) {
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"plan root": {
			{toolCall: "delegate_researcher", args: `{"task":"child-task investigate","step_id":"b"}`},
			{toolCall: "karta_plan_step", args: `{"step_id":"a","action":"start"}`},
			{toolCall: "karta_plan_step", args: `{"step_id":"a","action":"complete"}`},
			{toolCall: "delegate_researcher", args: `{"task":"child-task investigate","step_id":"b"}`},
			{content: "done"},
		},
		"child-task": {{content: "finding"}},
	}}
	a := newADKDelegating(t, g, agentSnap)
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "planned-run", Goal: "plan root", Model: "prov/m1", PlanSteps: []domain.IntentPlanStep{
		{ID: "a", Task: "Prepare", Agent: "root"}, {ID: "b", Task: "Investigate", Agent: "researcher", DependsOn: []string{"a"}},
	}}))
	var last *domain.GoalPlan
	for _, event := range events {
		if event.GoalPlan != nil {
			plan := event.GoalPlan.Plan
			last = &plan
		}
	}
	if last == nil || last.Steps[0].Status != "completed" || last.Steps[1].Status != "completed" || last.Steps[1].ExecutionID == "" {
		t.Fatalf("planned run did not complete both steps: %+v", last)
	}
	children, err := a.st.SessionExecutions("planned-run")
	if err != nil || len(children) != 2 {
		t.Fatalf("premature step must not create child: %+v, %v", children, err)
	}
}

func TestGoalPlanRevisionPreservesStartedWork(t *testing.T) {
	a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
	root, err := a.st.EnsureSession("plan-revisions", "research")
	if err != nil {
		t.Fatal(err)
	}
	steps := []domain.IntentPlanStep{{ID: "a", Task: "Research", Agent: "root"}, {ID: "b", Task: "Draft", DependsOn: []string{"a"}}}
	p := newGoalPlanController(a, make(chan domain.TimelineEvent, 16), runInput{sessionID: "plan-revisions", execID: root}, steps)
	if err := p.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.transition(t.Context(), "a", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	rewritten := append([]domain.IntentPlanStep(nil), steps...)
	rewritten[0].Task = "Different task"
	if err := p.revise(t.Context(), rewritten); err == nil {
		t.Fatal("started work must not be rewritten")
	}
	removed := []domain.IntentPlanStep{{ID: "b", Task: "Draft"}}
	if err := p.revise(t.Context(), removed); err == nil {
		t.Fatal("started work must not be removed")
	}
	updated := append([]domain.IntentPlanStep(nil), steps...)
	updated[1].Task = "Draft with citations"
	if err := p.revise(t.Context(), updated); err != nil {
		t.Fatal(err)
	}
	if p.plan.Revision != 3 || p.plan.Steps[0].Status != "running" || p.plan.Steps[1].Task != "Draft with citations" {
		t.Fatalf("unexpected revised plan: %+v", p.plan)
	}
}

func TestIncompleteGoalPlanIsPartialBeforeTerminalEvent(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, failedChild := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/failed_child=%t", loop, failedChild), func(t *testing.T) {
				root := []fakeGenStep{{content: "early answer"}}
				if failedChild {
					call, args := "delegate_researcher", `{"task":"child-task","step_id":"one"}`
					if loop == LoopLegacy {
						call, args = "delegate_agent", `{"agent":"researcher","task":"child-task","step_id":"one"}`
					}
					root = []fakeGenStep{{toolCall: call, args: args}, {content: "answer with gap"}}
				}
				gen := &routingGenerator{scripts: map[string][]fakeGenStep{"plan-incomplete": root, "child-task": {{reasoning: "no visible response"}}}}
				a := newADKDelegating(t, gen, agentSnap)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "plan-incomplete", Goal: "plan-incomplete", Model: "prov/m1", PlanSteps: []domain.IntentPlanStep{{ID: "one", Task: "Research", Agent: "researcher"}}}))
				_, _, status, err := a.st.ExecutionUsage("exec-root-plan-incomplete")
				if err != nil || status != "partial" {
					t.Fatalf("status %q, %v", status, err)
				}
				partial, notified := false, false
				for _, event := range events {
					if strings.Contains(event.Text, "unfinished plan steps: one") {
						notified = true
					}
					if event.ExecutionTelemetry != nil && event.ExecutionTelemetry.Phase == "partial" && event.ExecutionTelemetry.TerminationReason == "plan_incomplete" {
						partial = true
					}
				}
				if !partial || !notified {
					t.Fatalf("missing partial explanation: %+v", events)
				}
			})
		}
	}
}
