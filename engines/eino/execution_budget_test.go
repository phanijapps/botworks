package eino

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

type deadlineGenerator struct{ routingGenerator }

func (g *deadlineGenerator) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	for _, msg := range msgs {
		if msg.Role == schema.User && (strings.HasPrefix(msg.Content, "deadline child") || strings.HasPrefix(msg.Content, "deadline root")) {
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}
	return g.routingGenerator.Generate(ctx, msgs, opts...)
}

func TestRetrievalDeadlineProducesPartialRootOutcome(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() }))
	defer srv.Close()
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"retrieval root": {{toolCall: "karta_fetch_url", args: `{"url":"` + srv.URL + `"}`}, {content: "partial source summary"}},
	}}
	a := newADKDelegating(t, g, nil)
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "retrieval-deadline", Goal: "retrieval root", Model: "prov/m1",
		Budget: domain.GoalExecutionBudget{GoalTimeoutMS: 2000, RetrievalTimeoutMS: 30, RetrievalAttemptsPerHost: 2}}))
	status, _, err := a.st.ExecutionResult("exec-root-retrieval-deadline")
	if err != nil || status != "partial" {
		t.Fatalf("outcome: %s %v", status, err)
	}
	events, err := a.st.LatestExecutionEvents("retrieval-deadline", string(domain.EventExecutionTelemetry))
	if err != nil || !strings.Contains(events["exec-root-retrieval-deadline"], `"termination_reason":"retrieval_deadline_exceeded"`) {
		t.Fatalf("missing typed retrieval limit: %v %v", events, err)
	}
}

func TestModelCallLimitHasTypedOutcome(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &routingGenerator{scripts: map[string][]fakeGenStep{"*": {{toolCall: "clock.now", args: `{}`}}}}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "model-limit-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "goal", Model: "prov/m1", Budget: domain.GoalExecutionBudget{MaxModelCalls: 2}}))
			status, _, err := a.st.ExecutionResult("exec-root-" + sid)
			if err != nil || status != "failed" {
				t.Fatalf("status=%s err=%v", status, err)
			}
			events, err := a.st.LatestExecutionEvents(sid, string(domain.EventExecutionTelemetry))
			if err != nil || !strings.Contains(events["exec-root-"+sid], `"termination_reason":"model_call_limit"`) {
				t.Fatalf("typed limit missing: %v %v", events, err)
			}
		})
	}
}

func TestGoalDeadlineIsFailedAndRetainsWork(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			a := newADKDelegating(t, &deadlineGenerator{}, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "deadline-" + loop, Goal: "deadline root", Model: "prov/m1", Budget: domain.GoalExecutionBudget{GoalTimeoutMS: 30}}))
			status, detail, err := a.st.ExecutionResult("exec-root-deadline-" + loop)
			if err != nil || status != "failed" || !strings.Contains(detail, "goal deadline exceeded") {
				t.Fatalf("outcome: %s %q %v", status, detail, err)
			}
			rows, err := a.st.Replay("deadline-"+loop, 0, 20)
			if err != nil || len(rows) == 0 || rows[0].Role != "user" {
				t.Fatalf("goal was not retained: %+v %v", rows, err)
			}
			var found bool
			for _, event := range events {
				if event.ExecutionTelemetry != nil && event.ExecutionTelemetry.TerminationReason == "deadline_exceeded" {
					found = true
				}
			}
			if !found {
				// A cancelled stream may omit a live frame; the durable record is authoritative.
				stored, err := a.st.LatestExecutionEvents("deadline-"+loop, string(domain.EventExecutionTelemetry))
				if err != nil || len(stored) != 1 {
					t.Fatalf("missing deadline telemetry: %v %v", stored, err)
				}
				for _, payload := range stored {
					found = strings.Contains(payload, `"termination_reason":"deadline_exceeded"`)
				}
			}
			if !found {
				t.Fatal("deadline reason missing")
			}
		})
	}
}

func TestChildDeadlineCannotExtendParent(t *testing.T) {
	parent, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	child, stop := context.WithTimeout(parent, time.Second)
	defer stop()
	<-child.Done()
	if !errors.Is(child.Err(), context.DeadlineExceeded) {
		t.Fatalf("child context: %v", child.Err())
	}
	if deadline, ok := child.Deadline(); !ok {
		t.Fatal("missing inherited deadline")
	} else if pd, _ := parent.Deadline(); deadline.After(pd) {
		t.Fatal("child extended parent deadline")
	}
}

func TestDelegatedChildDeadlineDoesNotCancelParent(t *testing.T) {
	g := &deadlineGenerator{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"budget root": {{toolCall: "delegate_researcher", args: `{"task":"deadline child"}`}, {content: "partial answer"}},
	}}}
	a := newADKDelegating(t, g, agentSnap)
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "budget-child", Goal: "budget root", Model: "prov/m1",
		Budget: domain.GoalExecutionBudget{GoalTimeoutMS: 2000, ChildTimeoutMS: 30}}))
	execs, err := a.st.SessionExecutions("budget-child")
	if err != nil || len(execs) != 2 {
		t.Fatalf("executions: %+v %v", execs, err)
	}
	status, detail, err := a.st.ExecutionResult(execs[1].ID)
	if err != nil || status != "failed" || !strings.Contains(detail, "child deadline exceeded") {
		t.Fatalf("child outcome: %s %q %v", status, detail, err)
	}
	if status, _, err := a.st.ExecutionResult(execs[0].ID); err != nil || status != "partial" {
		t.Fatalf("parent must report partial work: %s %v", status, err)
	}
	rows, err := a.st.Replay("budget-child", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var retained bool
	for _, row := range rows {
		if row.Content == "partial answer" {
			retained = true
		}
	}
	if !retained {
		t.Fatal("parent's partial work was not retained")
	}
}
