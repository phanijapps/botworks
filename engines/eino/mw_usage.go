// The usage middleware (engine-adk-spine): WrapModel around every model
// call — the per-agent reasoning effort option goes on the call (D5), the
// per-call usage comes back onto the run totals (the legacy loop read it
// off each completion).

package eino

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type usageMW struct {
	adk.BaseChatModelAgentMiddleware
	st          *runState
	effort      string       // the agent's reasoning_effort ("" = provider default)
	opt         EffortOption // how it rides a call (the adapter's)
	name        string
	limit       int
	outputLimit int
	invoked     *atomic.Bool
	telemetry   *executionTelemetry
	steering    *steeringDispatch
}

func (m *usageMW) WrapModel(_ context.Context, inner model.BaseModel[*schema.Message], _ *adk.ModelContext) (model.BaseModel[*schema.Message], error) {
	// Slice 1 (D5): this is the one seam where a call's options are composed
	// — the effort rides every model call of the run, the usage comes back.
	return &usageModel{BaseModel: withEffort(inner, m.effort, m.opt), st: m.st, name: m.name, limit: m.limit, outputLimit: m.outputLimit, invoked: m.invoked, telemetry: m.telemetry, steering: m.steering}, nil
}

type usageModel struct {
	model.BaseModel[*schema.Message]
	st          *runState
	name        string
	limit       int
	outputLimit int
	invoked     *atomic.Bool
	telemetry   *executionTelemetry
	steering    *steeringDispatch
}

func (u *usageModel) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	opts = withOutputLimit(opts, u.outputLimit)
	var err error
	var slowPrepared bool
	if u.telemetry != nil {
		msgs, slowPrepared, err = u.telemetry.prepareSlowRequest(ctx, u.name, u.limit, msgs, opts)
	} else {
		err = checkModelRequest(u.name, u.limit, msgs, opts)
	}
	if err != nil {
		return nil, err
	}
	var invoke func(context.Context) (*schema.Message, error)
	bind := func() {
		boundModel, boundMsgs, boundOpts := u.BaseModel, msgs, opts
		invoke = func(callCtx context.Context) (*schema.Message, error) {
			return boundModel.Generate(callCtx, boundMsgs, boundOpts...)
		}
	}
	if u.telemetry != nil {
		if err := u.telemetry.a.admitHistoryHooks(ctx, u.telemetry.in.historyPolicy, u.telemetry.in.historyActors, bind); err != nil {
			if slowPrepared {
				u.telemetry.restoreSlowRequest(ctx)
			}
			return nil, err
		}
	} else {
		bind()
	}
	if u.invoked != nil {
		u.invoked.Store(true)
	}
	if u.telemetry != nil {
		u.telemetry.startModel(ctx)
	}
	timeout := 0
	if u.telemetry != nil {
		timeout = u.telemetry.in.budget.ModelTimeoutMS
	}
	stopObservation := func() {}
	if u.telemetry != nil {
		stopObservation = u.telemetry.observeSlowModel(ctx)
	}
	u.steering.dispatched(ctx, msgs)
	out, err := boundedModelCall(ctx, timeout, func(callCtx context.Context) (*schema.Message, error) {
		return invoke(callCtx)
	})
	stopObservation()
	if slowPrepared && err == nil && out != nil {
		u.telemetry.emitSlow(ctx, "A model response was received for the request containing the progress instruction.")
	}
	u.steering.observe(ctx, msgs, err == nil && out != nil)
	if err == nil {
		u.st.addUsage(out.ResponseMeta)
	}
	if u.telemetry != nil {
		var meta *schema.ResponseMeta
		if out != nil {
			meta = out.ResponseMeta
		}
		u.telemetry.finishModel(ctx, meta, err)
	}
	return out, err
}

// Stream hands the provider stream to streamPump, which books the LAST
// usage the provider reports (OpenAI-compatible servers send it once, on
// the final chunk), observes steering, and releases a silent provider on
// cancellation, deadline or a closed consumer. See model_stream.go.
func (u *usageModel) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	opts = withOutputLimit(opts, u.outputLimit)
	var err error
	var slowPrepared bool
	if u.telemetry != nil {
		msgs, slowPrepared, err = u.telemetry.prepareSlowRequest(ctx, u.name, u.limit, msgs, opts)
	} else {
		err = checkModelRequest(u.name, u.limit, msgs, opts)
	}
	if err != nil {
		return nil, err
	}
	var invoke func(context.Context) (*schema.StreamReader[*schema.Message], error)
	bind := func() {
		boundModel, boundMsgs, boundOpts := u.BaseModel, msgs, opts
		invoke = func(callCtx context.Context) (*schema.StreamReader[*schema.Message], error) {
			return boundModel.Stream(callCtx, boundMsgs, boundOpts...)
		}
	}
	if u.telemetry != nil {
		if err := u.telemetry.a.admitHistoryHooks(ctx, u.telemetry.in.historyPolicy, u.telemetry.in.historyActors, bind); err != nil {
			if slowPrepared {
				u.telemetry.restoreSlowRequest(ctx)
			}
			return nil, err
		}
	} else {
		bind()
	}
	if u.invoked != nil {
		u.invoked.Store(true)
	}
	if u.telemetry != nil {
		u.telemetry.startModel(ctx)
	}
	stopObservation := func() {}
	if u.telemetry != nil {
		stopObservation = u.telemetry.observeSlowModel(ctx)
	}
	var requestCtx context.Context
	var cancel context.CancelFunc
	var duration time.Duration
	if u.telemetry != nil && u.telemetry.in.budget.ModelTimeoutMS > 0 {
		duration = time.Duration(u.telemetry.in.budget.ModelTimeoutMS) * time.Millisecond
		requestCtx, cancel = context.WithTimeout(ctx, duration)
	} else {
		requestCtx, cancel = context.WithCancel(ctx)
	}
	streamError := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if duration > 0 && ctx.Err() == nil && errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
			return &modelCallTimeout{duration: duration}
		}
		return err
	}
	u.steering.dispatched(ctx, msgs)
	sr, err := invoke(requestCtx)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil && sr == nil {
		err = errors.New("model returned an empty stream")
	}
	if err != nil {
		err = streamError(err)
		if sr != nil {
			sr.Close()
		}
		cancel()
		u.steering.observe(ctx, msgs, false)
		stopObservation()
		if u.telemetry != nil {
			u.telemetry.finishModel(ctx, nil, err)
		}
		return nil, err
	}
	pump := &streamPump{
		u: u, ctx: ctx, requestCtx: requestCtx, cancel: cancel, sr: sr, msgs: msgs,
		slowPrepared: slowPrepared, stopObservation: stopObservation, classifyError: streamError,
	}
	return pump.start(), nil
}
