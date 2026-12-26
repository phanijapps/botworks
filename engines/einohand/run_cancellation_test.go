package einohand

import (
	"context"
	"errors"
	"testing"

	"zbot/zh/domain"
)

func TestCancelRunTargetsOnlyTheCurrentAttempt(t *testing.T) {
	e := New(Deps{})
	if e.CancellableRunID("chat") != "" || e.CancelRun("chat", "old") {
		t.Fatal("idle session exposes a cancellation target")
	}
	firstContext, cancelFirst := context.WithCancel(t.Context())
	defer cancelFirst()
	first := &liveRun{attemptID: "first", ctx: firstContext, cancel: cancelFirst}
	e.register("chat", first)
	if e.CancellableRunID("chat") != "first" {
		t.Fatal("the live first attempt must be cancellable")
	}
	e.release("chat", first)
	secondContext, cancelSecond := context.WithCancel(t.Context())
	defer cancelSecond()
	second := &liveRun{attemptID: "second", ctx: secondContext, cancel: cancelSecond}
	e.register("chat", second)
	if e.CancelRun("chat", "first") || secondContext.Err() != nil {
		t.Fatal("a stale request cancelled the newer attempt")
	}
	if !e.CancelRun("chat", "second") || secondContext.Err() == nil {
		t.Fatal("the current attempt did not stop")
	}
	if e.CancellableRunID("chat") != "" || e.CancelRun("chat", "second") {
		t.Fatal("the stopping attempt can still be cancelled")
	}
}

func TestRunFinalizationAndCancellationExclusive(t *testing.T) {
	e := New(Deps{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run := &liveRun{attemptID: "finishing", ctx: ctx, cancel: cancel}
	e.register("chat", run)
	if err := e.beginFinishing(run); err != nil {
		t.Fatal(err)
	}
	if e.CancellableRunID("chat") != "" || e.CancelRun("chat", "finishing") || ctx.Err() != nil {
		t.Fatal("final answer was still cancellable after the finish claim")
	}
	cancelledCtx, cancelSecond := context.WithCancel(t.Context())
	defer cancelSecond()
	second := &liveRun{attemptID: "cancelled", ctx: cancelledCtx, cancel: cancelSecond}
	e.register("chat", second)
	if !e.CancelRun("chat", "cancelled") || !errors.Is(e.beginFinishing(second), context.Canceled) {
		t.Fatal("a previously accepted Stop did not prevent finalization")
	}
}

func TestNormalFinalReplyClosesStopBeforePublishing(t *testing.T) {
	const sessionID = "answering"
	const reply = "the final reply"
	h := newHarness(t, scriptStep{text: reply, block: true})
	h.start()
	var attempt string
	var lookedUp, accepted bool
	publish := h.engine.publish
	h.engine.publish = func(ctx context.Context, event domain.TimelineEvent) error {
		if event.Kind == domain.EventAgentStep && event.Text == reply {
			lookedUp = true
			accepted = h.engine.CancelRun(sessionID, attempt)
		}
		return publish(ctx, event)
	}
	events, err := h.engine.RunGoal(t.Context(), domain.GoalRequest{SessionID: sessionID, Goal: "answer", Model: "fake/m"})
	if err != nil {
		t.Fatal(err)
	}
	attempt = h.engine.CancellableRunID(sessionID)
	if attempt == "" {
		t.Fatal("the blocked model has no cancellable attempt")
	}
	close(h.model.release)
	drain(t, events)
	status, _, err := h.st.ExecutionResult("exec-root-" + sessionID)
	if !lookedUp || accepted || err != nil || status != "completed" {
		t.Fatalf("terminal reply allowed Stop: checked=%t accepted=%t status=%q err=%v", lookedUp, accepted, status, err)
	}
}

func (e *Engine) register(sessionID string, run *liveRun) {
	e.mu.Lock()
	e.runs[sessionID] = run
	e.mu.Unlock()
}
