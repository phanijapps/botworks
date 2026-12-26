// The ROOT run wrapper (extracted from adapter.go, LOC budget): the
// goroutine RunGoal starts — cleanup, cancellation registration, channel
// close — around the shared runLoop. Children bypass it.

package eino

import (
	"context"

	"zbot/zh/domain"
)

// run is the ROOT wrapper: cleanup, cancellation registration, channel
// close. Children bypass it (no cancels-map entry, no channel close).
func (a *Adapter) run(ctx context.Context, cancel context.CancelFunc, events chan domain.TimelineEvent, in runInput) {
	defer func() {
		cancel()
		a.releaseSteerAdmission(context.WithoutCancel(ctx), in) // ctx-ok: record queued work after run cancellation
		close(events)
	}()
	if in.plan != nil {
		defer in.plan.cancelOutstanding(ctx)
	}
	if in.progress != nil {
		if err := in.progress.create(ctx); err != nil && in.plan.active() {
			a.finishRun(ctx, events, in, "failed", "could not persist goal progress", 0, 0)
			return
		}
	}
	// Root run: the answer was already emitted as the final agent step;
	// the run paths emit their own failure events (the caller observes
	// the stream, not the return value). The path is config-selected
	// (engine_loop); children follow the delegate tool's own path.
	var err error
	if a.loop == LoopADK {
		_, err = a.runAgent(ctx, events, in)
	} else {
		_, err = a.runLoop(ctx, events, in)
	}
	if err != nil {
		// Nothing further to do at the root: the failure event and
		// execution status were already recorded inside the run.
		_ = err
	}
}

func (a *Adapter) releaseSteerAdmission(ctx context.Context, in runInput) {
	in.admission.steerMu.Lock()
	defer in.admission.steerMu.Unlock()
	a.mu.Lock()
	if a.admissions[in.sessionID] == in.admission {
		delete(a.cancels, in.sessionID)
		delete(a.admissions, in.sessionID)
		delete(a.steerTargets, in.sessionID)
		delete(a.runAttr, in.sessionID)
	}
	// Drain while the registration is locked so a steer cannot be accepted
	// between queue inspection and run shutdown.
	pending := a.steers.Drain(steerQueueKey(in.sessionID, in.admission))
	a.mu.Unlock()
	for _, entry := range pending {
		a.recordUndeliveredSteer(ctx, in, entry)
	}
}
