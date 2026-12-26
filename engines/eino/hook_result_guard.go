package eino

import (
	"context"

	"zbot/shard/engine/hooks"
	"zbot/zh/domain"
)

const maxHookReviewBytes = 4096

// runResultHook refuses a result when a hook could inspect only a prefix.
// The registry runner reports the names it ran; other runners cannot provide
// host-verifiable no-match proof. No hooks means no review is needed.
func (a *Adapter) runResultHook(ctx context.Context, events chan domain.TimelineEvent, in runInput, ev domain.HookEvent, size int) domain.HookDecision {
	return a.runResultHookWithRunner(ctx, events, in, ev, size, a.hooks)
}

func (a *Adapter) runResultHookWithRunner(ctx context.Context, events chan domain.TimelineEvent, in runInput, ev domain.HookEvent, size int, runner domain.HookRunner) domain.HookDecision {
	d := a.runHookWithRunner(ctx, events, in, ev, runner)
	if size <= maxHookReviewBytes || runner == nil || d.Action == domain.HookBlock {
		return d
	}
	if _, trusted := runner.(*hooks.Runner); trusted {
		if ran, ok := d.Context["hooks"].([]string); ok && len(ran) == 0 {
			return d
		}
	}
	blocked := domain.HookDecision{Action: domain.HookBlock, Reason: "tool result exceeds the hook review limit; narrow the task"}
	a.emitHook(ctx, events, in, ev, blocked)
	return blocked
}
