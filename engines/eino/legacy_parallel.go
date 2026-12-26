package eino

import (
	"context"
	"sync"

	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
	"zbot/zh/progress"
)

// legacyToolRound uses the same occurrence scheduler and hook seam as ADK,
// then folds results back in the provider's original call order.
func (a *Adapter) legacyToolRound(ctx context.Context, events chan domain.TimelineEvent, in runInput, tracker *progress.Tracker, telemetry *executionTelemetry, offered []domain.Tool, calls []schema.ToolCall) []string {
	results := make([]string, len(calls))
	state := newRunState(in.maxSteps)
	state.tracker = tracker
	if in.parallel != nil && in.parallel.limit > 1 {
		state.round = newToolRound(calls, in.parallel.limit)
	}
	m := &persistenceMW{a: a, ctx: ctx, events: events, in: in, st: state, telemetry: telemetry, inventoryOverride: offered, useInventoryOverride: true}
	if state.round == nil {
		for i, call := range calls {
			results[i] = m.execute(ctx, call.Function.Name, call.Function.Arguments, call.ID, nil)
		}
		return results
	}
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Go(func() { results[i] = m.execute(ctx, call.Function.Name, call.Function.Arguments, call.ID, nil) })
	}
	wg.Wait()
	return results
}
