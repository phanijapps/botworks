package domain

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestTurnNestedFailure(t *testing.T) {
	var report TurnReport
	ctx, owner := BeginTurn(WithTurnObserver(t.Context(), func(r TurnReport) { report = r }), AgentChat)
	_, nested := BeginTurn(ctx, AgentSession)
	if nested != nil {
		t.Fatal("two owners")
	}
	TurnFrom(ctx).MarkOutcome(Failed)
	owner.Finish(Success)
	if report.Outcome != Failed || report.Path != AgentChat {
		t.Fatal(report)
	}
}

func TestTurnVirtualWaitAndBoundedTotals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reports []TurnReport
		ctx, owner := BeginTurn(WithTurnObserver(t.Context(), func(r TurnReport) { reports = append(reports, r) }), AgentSession)
		child := ChildExecution(ctx)
		round := NextRound(child, false)
		tool := NextTool(round)
		wait := StartPhase(tool, ProcessWait)
		time.Sleep(20 * time.Second)
		wait.End(context.Canceled)
		for i := range 300 {
			round := NextRound(ctx, i > 0)
			provider := StartPhase(round, ProviderCall)
			provider.EndProvider(context.Canceled, 30, 10, Usage{Input: Count(7, true), Cached: Count(0, i == 0)})
		}
		owner.Finish(Cancelled)
		owner.Finish(Success)
		if len(reports) != 1 {
			t.Fatal("duplicate completion")
		}
		r := reports[0]
		if r.Elapsed != 20*time.Second || r.Outcome != Cancelled || r.Rounds != 301 || r.Retries != 299 || r.Tools != 1 || r.Dropped != 45 || len(r.Spans) != 256 {
			t.Fatalf("incorrect totals: %+v", r)
		}
		if s := r.Spans[0]; s.Execution != 2 || s.Round != 1 || s.Tool != 1 || s.Outcome != Cancelled || s.Elapsed != 20*time.Second {
			t.Fatal(s)
		}
		if r.Usage.Input.Value != 2100 || r.Usage.Input.Reports != 300 || r.Usage.Cached.Reports != 1 || r.Usage.Cached.Value != 0 || r.Usage.Output.Reports != 0 || r.Estimate != 3000 {
			t.Fatal(r.Usage)
		}
	})
}
