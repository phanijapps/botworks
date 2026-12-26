package eino

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// executionTelemetry owns phase timing for one execution. time.Time retains
// its monotonic clock for local durations while its JSON representation is UTC.
type executionTelemetry struct {
	mu                sync.Mutex
	toolMu            sync.Mutex
	activeTools       int
	a                 *Adapter
	events            chan domain.TimelineEvent
	closed            bool // the run has returned; never send on its channel again (the stream pump may finish late)
	in                runInput
	st                *runState
	started           time.Time
	phaseStart        time.Time
	currentPhase      string
	durations         map[string]time.Duration
	now               func() time.Time
	completedCalls    int
	unknownUsage      bool
	terminationReason string
	slowPending       bool
	waiting           bool // the current model request crossed the slow-work threshold and is still silent
}

// telemetryGenerator adapts the legacy loop's generator to the same phase
// reporting used by the ADK middleware.
type telemetryGenerator struct {
	inner   chatGenerator
	tracker *executionTelemetry
	// beforeInvoke runs once admission and the size guard have passed and
	// the request is about to be handed to the provider; nothing after it is
	// a local refusal. The legacy loop records steering dispatch here.
	beforeInvoke func(context.Context, []*schema.Message)
}

func (g *telemetryGenerator) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	provider, modelID, _, _ := g.tracker.in.selectedModel()
	var err error
	var slowPrepared bool
	msgs, slowPrepared, err = g.tracker.prepareSlowRequest(ctx, provider+"/"+modelID, g.tracker.a.inputBudget(g.tracker.in), msgs, opts)
	if err != nil {
		return nil, err
	}
	var invoke func(context.Context) (*schema.Message, error)
	if err := g.tracker.a.admitHistoryHooks(ctx, g.tracker.in.historyPolicy, g.tracker.in.historyActors, func() {
		boundModel, boundMsgs, boundOpts := g.inner, msgs, opts
		invoke = func(callCtx context.Context) (*schema.Message, error) {
			return boundModel.Generate(callCtx, boundMsgs, boundOpts...)
		}
	}); err != nil {
		if slowPrepared {
			g.tracker.restoreSlowRequest(ctx)
		}
		return nil, err
	}
	if g.tracker.in.modelInvoked != nil {
		g.tracker.in.modelInvoked.Store(true)
	}
	g.tracker.startModel(ctx)
	stopObservation := g.tracker.observeSlowModel(ctx)
	if g.beforeInvoke != nil {
		g.beforeInvoke(ctx, msgs)
	}
	out, err := boundedModelCall(ctx, g.tracker.in.budget.ModelTimeoutMS, func(callCtx context.Context) (*schema.Message, error) {
		return invoke(callCtx)
	})
	stopObservation()
	if slowPrepared && err == nil && out != nil {
		g.tracker.emitSlow(ctx, "A model response was received for the request containing the progress instruction.")
	}
	var meta *schema.ResponseMeta
	if out != nil {
		meta = out.ResponseMeta
	}
	if err == nil {
		g.tracker.st.addUsage(meta)
	}
	g.tracker.finishModel(ctx, meta, err)
	return out, err
}

func newExecutionTelemetry(a *Adapter, events chan domain.TimelineEvent, in runInput, st *runState) *executionTelemetry {
	now := time.Now()
	return &executionTelemetry{a: a, events: events, in: in, st: st, started: now, phaseStart: now, durations: make(map[string]time.Duration), now: time.Now}
}

func (t *executionTelemetry) startModel(ctx context.Context) {
	t.mu.Lock()
	t.waiting = false
	t.mu.Unlock()
	t.phase(ctx, "model")
}

// markWaiting records that the current model request crossed the slow-work
// observation threshold. It is an observation: the request stays in flight.
func (t *executionTelemetry) markWaiting(ctx context.Context) {
	t.mu.Lock()
	t.waiting = true
	t.mu.Unlock()
	t.phase(ctx, "waiting")
}

// receiving returns the phase to model once the provider produced a real
// chunk; a request is only waiting while it is silent.
func (t *executionTelemetry) receiving(ctx context.Context) {
	t.mu.Lock()
	if !t.waiting {
		t.mu.Unlock()
		return
	}
	t.waiting = false
	t.mu.Unlock()
	t.phase(ctx, "model")
}

func (t *executionTelemetry) setTerminationReason(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.terminationReason = reason
}

func (t *executionTelemetry) fail(ctx context.Context, err error, calls int) {
	phase := "failed"
	if errors.Is(ctx.Err(), context.Canceled) || (ctx.Err() == nil && errors.Is(err, context.Canceled)) {
		phase = "cancelled"
	}
	if errors.Is(err, adk.ErrExceedMaxIterations) && t.in.budget.MaxModelCalls > 0 && calls >= t.in.budget.MaxModelCalls {
		t.setTerminationReason("model_call_limit")
	}
	var modelTimeout *modelCallTimeout
	if errors.As(err, &modelTimeout) {
		t.setTerminationReason("model_timeout")
	}
	var overflow *localContextOverflow
	if errors.As(err, &overflow) {
		t.setTerminationReason("local_context_overflow")
	}
	t.phase(ctx, phase)
}

func (t *executionTelemetry) startTool(ctx context.Context) {
	t.toolMu.Lock()
	defer t.toolMu.Unlock()
	t.activeTools++
	if t.activeTools == 1 {
		t.phase(ctx, "tool")
	}
}

func (t *executionTelemetry) finishTool(ctx context.Context) {
	t.toolMu.Lock()
	defer t.toolMu.Unlock()
	t.activeTools--
	if t.activeTools == 0 {
		t.phase(ctx, "running")
	}
}

func (t *executionTelemetry) finishModel(ctx context.Context, meta *schema.ResponseMeta, err error) {
	t.mu.Lock()
	if err == nil {
		t.completedCalls++
		if meta == nil || meta.Usage == nil {
			t.unknownUsage = true
		}
	} else {
		// A failed or cancelled request can still have consumed tokens.
		t.unknownUsage = true
	}
	t.mu.Unlock()
	t.phase(ctx, "running")
}

func (t *executionTelemetry) phase(ctx context.Context, phase string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if t.currentPhase != "" {
		t.durations[t.currentPhase] += now.Sub(t.phaseStart)
	}
	elapsed, phaseElapsed := now.Sub(t.started).Milliseconds(), int64(0)
	started := now.UTC()
	durations := make(map[string]int64, len(t.durations))
	for name, value := range t.durations {
		durations[name] = value.Milliseconds()
	}
	provider, model, source, reason := t.in.selectedModel()
	p := &domain.ExecutionTelemetry{Phase: phase, ObservedAt: now.UTC(), PhaseStartedAt: &started,
		ElapsedMS: &elapsed, PhaseElapsedMS: &phaseElapsed, PhaseDurationsMS: durations, Model: provider + "/" + model, ModelSource: source, ModelReason: reason, UsageStatus: "pending"}
	limit := t.in.budget.GoalTimeoutMS
	if t.in.isChild {
		limit = t.in.budget.ChildTimeoutMS
	}
	if limit > 0 {
		n := int64(limit)
		p.BudgetMS = &n
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := deadline.Sub(now).Milliseconds()
		if remaining < 0 {
			remaining = 0
		}
		p.BudgetRemainingMS = &remaining
	}
	if t.unknownUsage {
		p.UsageStatus = "unknown"
	} else if t.completedCalls > 0 {
		p.UsageStatus = "available"
		in, out := t.st.usage()
		p.TokensIn, p.TokensOut = &in, &out
	}
	if phase == "failed" && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		p.TerminationReason = "deadline_exceeded"
	}
	if phase == "partial" {
		p.TerminationReason = t.in.partial.get()
	}
	if phase == "failed" && p.TerminationReason == "" {
		p.TerminationReason = t.terminationReason
	}
	t.currentPhase, t.phaseStart = phase, now
	evt := domain.TimelineEvent{ID: t.a.idGen(), SessionID: t.in.sessionID, ExecutionID: t.in.execID,
		Agent: t.in.agent(), Kind: domain.EventExecutionTelemetry, Timestamp: now.UTC(), ExecutionTelemetry: p}
	payload, err := json.Marshal(evt)
	if err != nil {
		return
	}
	if err = t.a.st.AppendEvent(store.Event{ID: evt.ID, SessionID: evt.SessionID, ExecutionID: evt.ExecutionID,
		Kind: string(evt.Kind), Payload: string(payload), CreatedAt: now.UTC().Format(time.RFC3339Nano)}); err != nil {
		return
	}
	if t.a.bus != nil {
		_ = t.a.bus.Publish(context.Background(), evt) //nolint:errcheck // ctx-ok: durable event notification must survive run cancellation
	}
	// Durable and published above; only the in-memory stream is skipped once
	// the run has closed it, which would otherwise panic the daemon.
	if t.closed {
		return
	}
	select {
	case t.events <- evt:
	case <-ctx.Done():
	}
}

// markClosed stops further sends on the run's event channel. The run calls
// it before closing the channel; a late stream pump still records its
// outcome durably and on the bus, just not into the closed stream.
func (t *executionTelemetry) markClosed() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}
