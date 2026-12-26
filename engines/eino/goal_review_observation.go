package eino

import (
	"context"
	"time"
)

// observeSlowReview reports a pending review without cancelling it or claiming
// that an already-dispatched request has received steering.
func (t goalSynthesisTool) observeSlowReview(ctx context.Context) func() {
	ms := t.in.budget.SlowObservationMS
	if ms <= 0 {
		ms = 60_000
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	observerCtx, cancel := context.WithCancel(ctx)
	go func() {
		defer close(done)
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-stop:
		case <-observerCtx.Done():
		case <-timer.C:
			if observerCtx.Err() == nil {
				tracker := executionTelemetry{a: t.adapter, in: t.in, events: t.events}
				tracker.emitSlow(observerCtx, "Independent evidence review is still waiting for the model; the request remains in flight.")
			}
		}
	}()
	return func() { cancel(); close(stop); <-done }
}
