package eino

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

func TestBoundedModelCallDistinguishesDeadlines(t *testing.T) {
	wait := func(ctx context.Context) (*schema.Message, error) { <-ctx.Done(); return nil, ctx.Err() }
	start := time.Now()
	_, err := boundedModelCall(t.Context(), 20, wait)
	var timeout *modelCallTimeout
	if !errors.As(err, &timeout) || time.Since(start) > time.Second {
		t.Fatalf("missing call timeout: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = boundedModelCall(ctx, 1000, wait)
	if !errors.Is(err, context.Canceled) || errors.As(err, &timeout) {
		t.Fatalf("parent cancellation misclassified: %v", err)
	}
	ctx, cancel = context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	_, err = boundedModelCall(ctx, 1000, wait)
	if !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) {
		t.Fatalf("parent deadline misclassified: %v", err)
	}
}

func TestBoundedModelCallRejectsNilResponse(t *testing.T) {
	for _, timeout := range []int{0, 1000} {
		_, err := boundedModelCall(t.Context(), timeout, func(context.Context) (*schema.Message, error) { return nil, nil })
		var modelTimeout *modelCallTimeout
		if err == nil || !strings.Contains(err.Error(), "empty response") || errors.As(err, &modelTimeout) {
			t.Fatalf("timeout=%d: nil response returned %v", timeout, err)
		}
	}
}

func TestBoundedModelCallPreservesParentCancellation(t *testing.T) {
	for _, timeout := range []int{0, 1000} {
		for _, result := range []*schema.Message{nil, {Content: "late success"}} {
			ctx, cancel := context.WithCancel(t.Context())
			_, err := boundedModelCall(ctx, timeout, func(context.Context) (*schema.Message, error) {
				cancel()
				return result, nil
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("timeout=%d, result=%v: %v", timeout, result, err)
			}
		}
	}
}

func TestChildModelTimeoutLeavesPartialParentInBothLoops(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			tool, args := "delegate_researcher", `{"task":"deadline child"}`
			if loop == LoopLegacy {
				tool, args = "delegate_agent", `{"agent":"researcher","task":"deadline child"}`
			}
			g := &deadlineGenerator{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"budget root": {{toolCall: tool, args: args}, {content: "partial answer"}}}}}
			a := newADKDelegating(t, g, agentSnap)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "child-model-timeout-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "budget root", Model: "prov/m1", Budget: domain.GoalExecutionBudget{GoalTimeoutMS: 2000, ChildTimeoutMS: 1000, ModelTimeoutMS: 80}}))
			execs, err := a.st.SessionExecutions(sid)
			if err != nil || len(execs) != 2 {
				t.Fatalf("executions: %+v %v", execs, err)
			}
			status, detail, err := a.st.ExecutionResult(execs[1].ID)
			if err != nil || status != "failed" || !strings.Contains(detail, "model request timed out") {
				t.Fatalf("child outcome: %s %q %v", status, detail, err)
			}
			status, _, err = a.st.ExecutionResult(execs[0].ID)
			if err != nil || status != "partial" {
				t.Fatalf("parent outcome: %s %v", status, err)
			}
			stored, err := a.st.LatestExecutionEvents(sid, string(domain.EventExecutionTelemetry))
			if err != nil || !strings.Contains(stored[execs[0].ID], `"termination_reason":"model_timeout"`) {
				t.Fatalf("parent timeout reason: %v %v", stored, err)
			}
		})
	}
}

type toolThenTimeout struct{ calls atomic.Int32 }

func (g *toolThenTimeout) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	if g.calls.Add(1) == 1 {
		return toolCallMsg("counted_tool", `{}`), nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestModelTimeoutDoesNotReplayCompletedTool(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			gen := &toolThenTimeout{}
			a := newADKDelegating(t, gen, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			var toolCalls atomic.Int32
			a.toolProv = &liveProvider{ts: []domain.Tool{fnTool{name: "counted_tool", fn: func(string) string { toolCalls.Add(1); return "completed work" }}}}
			sid := "model-timeout-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "run tool", Model: "prov/m1", Budget: domain.GoalExecutionBudget{GoalTimeoutMS: 2000, ModelTimeoutMS: 80}}))
			if gen.calls.Load() != 2 || toolCalls.Load() != 1 {
				t.Fatalf("calls: model=%d tool=%d", gen.calls.Load(), toolCalls.Load())
			}
			status, detail, err := a.st.ExecutionResult("exec-root-" + sid)
			if err != nil || status != "failed" || !strings.Contains(detail, "model request timed out") {
				t.Fatalf("outcome: %s %q %v", status, detail, err)
			}
			events, err := a.st.LatestExecutionEvents(sid, string(domain.EventExecutionTelemetry))
			if err != nil || !strings.Contains(events["exec-root-"+sid], `"termination_reason":"model_timeout"`) {
				t.Fatalf("timeout telemetry: %v %v", events, err)
			}
		})
	}
}
