package eino

import (
	"context"

	"zbot/zh/domain"
)

func (a *Adapter) runHook(ctx context.Context, events chan domain.TimelineEvent, in runInput, ev domain.HookEvent) domain.HookDecision {
	return a.runHookWithRunner(ctx, events, in, ev, a.hooks)
}

// runHook raises one event through the runner and emits the decision. A
// runner error becomes a warn (visible), never a run failure.
func (a *Adapter) runHookWithRunner(ctx context.Context, events chan domain.TimelineEvent, in runInput, ev domain.HookEvent, runner domain.HookRunner) domain.HookDecision {
	if runner == nil {
		return domain.HookDecision{Action: domain.HookAllow}
	}
	// EXECUTION ignores the run's cancellation (a terminal audit hook must
	// run) — each hook is bounded by its OWN manifest timeout, so a slow
	// earlier hook can never downgrade a later blocking one to a warning;
	// STREAMING keeps the cancellable ctx, so a vanished consumer can never
	// wedge the run on a full channel.
	var release func()
	if in.parallel != nil && in.parallel.limit > 1 {
		release, _ = in.parallel.acquireEffect(context.WithoutCancel(ctx), "hook") //nolint:errcheck // uncancellable context and fixed valid weight
	}
	d, err := runner.Run(context.WithoutCancel(ctx), ev)
	if release != nil {
		release()
	}
	if err != nil {
		d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner: " + err.Error()}
	}
	if (ev.Event == domain.HookPreToolUse || ev.Event == domain.HookPostToolUse) && ev.ToolName == repostToolName {
		safe := d
		safe.Context = map[string]any{"candidate_inspected_privately": true}
		safe.Reason = ""
		a.emitHook(ctx, events, in, ev, safe)
		return d
	}
	if (ev.Event == domain.HookPreToolUse || ev.Event == domain.HookPostToolUse) && ev.ToolName == readFeedToolName {
		safe := d
		safe.Context = map[string]any{"feed_inspected_privately": true}
		safe.Reason = ""
		a.emitHook(ctx, events, in, ev, safe)
		return d
	}
	if ev.Event == domain.HookSubagentStop && in.isChild && in.historyPolicy.hasFeeds() {
		safe := d
		safe.Context = map[string]any{"child_reviewed_privately": true}
		if safe.Reason != "" {
			safe.Reason = "child review requires attention"
		}
		a.emitHook(ctx, events, in, ev, safe)
		return safe
	}
	// Hook output can repeat an unapproved tool result. The decision is
	// observable without publishing its free-form reason or input payload.
	if ev.Event == domain.HookPostToolUse {
		safe := d
		safe.Context = map[string]any{"result_saved_locally": true}
		if safe.Action == domain.HookBlock {
			safe.Reason = "tool result not approved"
		} else if safe.Reason != "" {
			safe.Reason = "tool review requires attention"
		}
		a.emitHook(ctx, events, in, ev, safe)
		return d
	}
	// Other decisions carry their ordinary hook context.
	if len(ev.Payload) > 0 {
		if d.Context == nil {
			d.Context = map[string]any{}
		}
		d.Context["payload"] = ev.Payload
	}
	a.emitHook(ctx, events, in, ev, d)
	return d
}
