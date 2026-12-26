package eino

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

const slowSteeringInstruction = "Progress check: Focus on the current goal and remaining acceptance criteria. Reuse completed authorized work, avoid repeating tool calls, and finish with a grounded result that identifies any gaps."

// slowGoalExcerptBytes bounds the original-goal excerpt the automatic
// progress instruction carries.
const slowGoalExcerptBytes = 600

// slowInstructionFor binds the progress check to what this run is for, so a
// slow model is pointed back at the original goal instead of a generic nudge.
// The run's opening goal is the context the engine holds today; the session's
// durable original intent and acceptance criteria (preserve-research-session-
// intent) extend this same seam rather than adding a second instruction.
func slowInstructionFor(goal string) string {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return slowSteeringInstruction
	}
	return slowSteeringInstruction + "\n\nOriginal goal of this run (do not drift): " + clipHandoffText(goal, slowGoalExcerptBytes)
}

// observeSlowModel reports waiting without interrupting or replaying the call.
// The instruction is consumed only by this execution's next model request.
func (t *executionTelemetry) observeSlowModel(ctx context.Context) func() {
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
			return
		case <-ctx.Done():
			return
		case <-timer.C:
			if ctx.Err() != nil {
				return
			}
			t.mu.Lock()
			t.slowPending = true
			t.mu.Unlock()
			t.markWaiting(observerCtx)
			t.emitSlow(observerCtx, "Waiting for the model; a progress instruction is queued if there is another model request.")
		}
	}()
	return func() { cancel(); close(stop); <-done }
}

// prepareSlowRequest never lets optional steering turn a fitting request into
// a context overflow. If necessary the nudge remains queued for a later turn.
func (t *executionTelemetry) prepareSlowRequest(ctx context.Context, name string, limit int, msgs []*schema.Message, opts []model.Option) ([]*schema.Message, bool, error) {
	if err := t.finalizeReadyHandoffs(ctx, msgs); err != nil {
		return nil, false, err
	}
	msgs, err := t.projectSelectedHandoffs(ctx, msgs)
	if err != nil {
		return nil, false, err
	}
	t.mu.Lock()
	pending := t.slowPending
	t.slowPending = false
	t.mu.Unlock()
	if !pending {
		return msgs, false, checkModelRequest(name, limit, msgs, opts)
	}
	candidate := append([]*schema.Message(nil), msgs...)
	candidate = append(candidate, schema.UserMessage(slowInstructionFor(t.in.goal)))
	if err := checkModelRequest(name, limit, candidate, opts); err == nil {
		t.emitSlow(ctx, "Progress instruction prepared for a model request; dispatch is not yet confirmed.")
		return candidate, true, nil
	}
	t.mu.Lock()
	t.slowPending = true
	t.mu.Unlock()
	if err := checkModelRequest(name, limit, msgs, opts); err != nil {
		return nil, false, err
	}
	t.emitSlow(ctx, "Progress instruction remains queued because it does not fit this request.")
	return msgs, false, nil
}

// restoreSlowRequest keeps an instruction available when admission failed
// before the prepared request could be sent.
func (t *executionTelemetry) restoreSlowRequest(ctx context.Context) {
	t.mu.Lock()
	t.slowPending = true
	t.mu.Unlock()
	t.emitSlow(ctx, "Progress instruction was not admitted; it remains available only if this run makes another request.")
}

func (t *executionTelemetry) emitSlow(ctx context.Context, text string) {
	ev := domain.TimelineEvent{ID: t.a.idGen(), SessionID: t.in.sessionID, ExecutionID: t.in.execID, Kind: domain.EventAgentStep, Agent: t.in.agent(), Timestamp: time.Now().UTC(), Text: text}
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err = t.a.st.AppendEventContext(writeCtx, store.Event{ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: string(payload), CreatedAt: ev.Timestamp.Format(time.RFC3339Nano)}); err != nil {
		return
	}
	if t.a.bus != nil {
		_ = t.a.bus.Publish(ctx, ev)
	} //nolint:errcheck // durable event already recorded
	// The run may have closed its stream by the time a slow observation fires.
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	select {
	case t.events <- ev:
	default:
	}
}
