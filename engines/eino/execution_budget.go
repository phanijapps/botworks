package eino

import (
	"context"
	"errors"
	"fmt"
	"time"

	"zbot/shard/engine/providers"
	"zbot/zh/domain"
)

// rootRunContext preserves the engine's detached caller lifetime while
// enforcing the daemon-assigned absolute goal deadline across analysis.
func rootRunContext(req domain.GoalRequest) (context.Context, context.CancelFunc) {
	base := context.Background() // ctx-ok: F-23 detach (follow-up backend-engine-run-ownership)
	deadline := req.Deadline
	if deadline.IsZero() && req.Budget.GoalTimeoutMS > 0 {
		deadline = time.Now().Add(time.Duration(req.Budget.GoalTimeoutMS) * time.Millisecond)
	}
	if !deadline.IsZero() {
		return context.WithDeadline(base, deadline)
	}
	return context.WithCancel(base)
}

func deadlineMessage(in runInput) string {
	if in.isChild {
		return "child deadline exceeded"
	}
	return "goal deadline exceeded"
}

func (a *Adapter) stopContextRun(ctx context.Context, events chan domain.TimelineEvent, in runInput, emit emitFunc, telemetry *executionTelemetry, tokensIn, tokensOut int64) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		message := deadlineMessage(in)
		telemetry.phase(ctx, "failed")
		emit(domain.EventSession, message)
		a.finishRun(ctx, events, in, "failed", message, tokensIn, tokensOut)
		return fmt.Errorf("engine: %s: %w", message, context.DeadlineExceeded)
	}
	telemetry.phase(ctx, "cancelled")
	emit(domain.EventSession, "run cancelled")
	a.finishRun(ctx, events, in, "cancelled", "", tokensIn, tokensOut)
	return fmt.Errorf("engine: cancelled: %w", ctx.Err())
}

func (d delegateTool) runChildWithBudget(child *runInput, model string) (string, error) {
	ctx := d.ctx
	cancel := func() {}
	if child.budget.ChildTimeoutMS > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(child.budget.ChildTimeoutMS)*time.Millisecond)
	}
	defer cancel()
	worker := d
	worker.ctx = ctx
	if child.modelSource == "agent_pin" && d.adapter.pinnedModelPolicy != nil {
		if err := d.adapter.pinnedModelPolicy(child.routingRoot, model); err != nil {
			d.adapter.finishRun(ctx, d.events, *child, "failed", err.Error(), 0, 0)
			return "", err
		}
	}
	if err := worker.resolveChildModel(child, model); err != nil {
		if child.modelSource != "intent" {
			d.adapter.finishRun(ctx, d.events, *child, "failed", err.Error(), 0, 0)
			return "", err
		}
		child.modelSource, child.modelReason = "fallback", "Assigned provider unavailable before invocation; inherited parent model."
	}
	tier := d.adapter.modelTier(child.prov, child.modelID)
	child.assignedTier = tier
	knownLocal := tier == "local"
	sameRoot := child.rootTier == "unknown" && tier == "unknown" && child.providerName+"/"+child.modelID == child.routingRoot && child.routingRootFingerprint != "" && providers.Fingerprint(child.prov) == child.routingRootFingerprint
	if (child.localOnly && !knownLocal) || (child.rootLocal && !knownLocal && !sameRoot) {
		err := fmt.Errorf("local-only policy: resolved child model is not known local")
		d.adapter.finishRun(ctx, d.events, *child, "failed", err.Error(), 0, 0)
		return "", err
	}
	child.selection = &modelSelection{}
	child.selection.bind(child.prov, child.modelID, child.token, child.modelSource, child.modelReason, child.fallbackOrigin)
	answer, err := d.adapter.runChild(ctx, d.events, *child)
	var timeout *modelCallTimeout
	if errors.As(err, &timeout) {
		child.partial.mark("model_timeout")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && d.ctx.Err() == nil {
		child.partial.mark("child_deadline_exceeded")
	}
	return answer, err
}

// failSeedContext records cancellation even when history preparation is interrupted.
func (a *Adapter) failSeedContext(ctx context.Context, s *runSetup, in runInput, err error) error {
	st := newRunState(in.maxSteps)
	s.telemetry = newExecutionTelemetry(a, s.events, in, st)
	return a.failRun(ctx, s, in, st, err)
}
