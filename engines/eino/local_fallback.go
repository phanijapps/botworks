package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// LocalModelFallback admits an immutable eligible local binding for one call.
// The host rechecks the binding before accepting the result.
type LocalModelFallback func(context.Context, string, string, string, string, string, bool, func(providers.Provider, string, string, int) error) error

// SetLocalModelFallback installs the host's local candidate selector.
func (a *Adapter) SetLocalModelFallback(fn LocalModelFallback) { a.localModelFallback = fn }

type localFallbackGenerator struct {
	mu                  sync.Mutex
	a                   *Adapter
	in                  runInput
	events              chan domain.TimelineEvent
	current             chatGenerator
	tried               bool
	selected            string
	selectedFingerprint string
}

func (g *localFallbackGenerator) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.selected != "" {
		var result *schema.Message
		err := g.a.localModelFallback(ctx, g.in.routingRoot, g.in.providerName+"/"+g.in.modelID, g.in.agent(), g.selected, g.selectedFingerprint, true, func(p providers.Provider, modelID, token string, limit int) error {
			if err := checkModelRequest(p.Name+"/"+modelID, limit, messages, opts); err != nil {
				return err
			}
			candidate, err := g.a.newModel(ctx, p, token, modelID)
			if err != nil {
				return err
			}
			invoke, err := g.a.bindHistoryGenerator(ctx, g.in, candidate, messages, opts)
			if err != nil {
				return err
			}
			result, err = invoke(ctx)
			return err
		})
		return result, err
	}
	var connected, wrote, attemptedDial atomic.Bool
	trace := &httptrace.ClientTrace{ConnectStart: func(string, string) { attemptedDial.Store(true) }, GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }, WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) }}
	callCtx := httptrace.WithClientTrace(ctx, trace)
	first := !g.tried
	g.tried = true
	result, err := g.current.Generate(callCtx, messages, opts...)
	if err == nil {
		return result, nil
	}
	if !first || ctx.Err() != nil || !attemptedDial.Load() || connected.Load() || wrote.Load() || !definitiveDialFailure(err) {
		return result, err
	}
	var fallback *schema.Message
	fallbackErr := g.a.localModelFallback(ctx, g.in.routingRoot, g.in.providerName+"/"+g.in.modelID, g.in.agent(), "", "", true, func(p providers.Provider, modelID, token string, limit int) error {
		if err := checkModelRequest(p.Name+"/"+modelID, limit, messages, opts); err != nil {
			return err
		}
		candidate, err := g.a.newModel(ctx, p, token, modelID)
		if err != nil {
			return err
		}
		invoke, err := g.a.bindHistoryGenerator(ctx, g.in, candidate, messages, opts)
		if err != nil {
			return err
		}
		if g.in.chargeReview == nil || !g.in.chargeReview() {
			return errors.New("fallback: model-call budget exhausted")
		}
		if err := g.emit(ctx, p.Name+"/"+modelID); err != nil {
			return err
		}
		g.selected, g.selectedFingerprint = p.Name+"/"+modelID, providers.RoutingFingerprint(p)
		g.in.selection.bind(p, modelID, token, "fallback", "Assigned cloud model could not be reached; selected an eligible local model.", g.in.providerName+"/"+g.in.modelID)
		fallback, err = invoke(ctx)
		return err
	})
	if fallbackErr != nil {
		return nil, fmt.Errorf("assigned model unavailable; local fallback failed: %w", fallbackErr)
	}
	return fallback, nil
}

func definitiveDialFailure(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial" && !op.Timeout()
}

func (g *localFallbackGenerator) emit(ctx context.Context, selected string) error {
	now := time.Now().UTC()
	telemetry := &domain.ExecutionTelemetry{Phase: "model", ObservedAt: now, Model: selected, ModelSource: "fallback", ModelReason: "Assigned cloud model could not be reached; selected an eligible local model.", UsageStatus: "pending"}
	event := domain.TimelineEvent{ID: g.a.idGen(), SessionID: g.in.sessionID, ExecutionID: g.in.execID, Agent: g.in.agent(), Kind: domain.EventExecutionTelemetry, Timestamp: now, Text: "Assigned cloud model unavailable; trying local fallback", ExecutionTelemetry: telemetry}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if err := g.a.st.AppendEvent(store.Event{ID: event.ID, SessionID: event.SessionID, ExecutionID: event.ExecutionID, Kind: string(event.Kind), Payload: string(payload), CreatedAt: now.Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	if g.a.bus != nil {
		_ = g.a.bus.Publish(context.WithoutCancel(ctx), event) //nolint:errcheck // ctx-ok: persisted fallback survives cancellation
	}
	select {
	case g.events <- event:
	case <-ctx.Done():
	default:
	}
	return nil
}

func (a *Adapter) fallbackModel(in runInput, events chan domain.TimelineEvent, current chatGenerator) chatGenerator {
	if in.restrictedAfterFallback {
		return &boundLocalGenerator{a: a, in: in}
	}
	if in.localOnly || in.rootLocal {
		return &restrictedGenerator{a: a, in: in}
	}
	if !a.fallbackEligible(in) {
		return current
	}
	return &localFallbackGenerator{a: a, in: in, events: events, current: current}
}

func (a *Adapter) fallbackEligible(in runInput) bool {
	return in.isChild && in.modelSource == "intent" && in.assignedTier == "cloud" && in.selection != nil && in.chargeReview != nil && a.localModelFallback != nil
}

// boundLocalGenerator keeps a fallback subtree local on every model call.
type boundLocalGenerator struct {
	a  *Adapter
	in runInput
}

func (g *boundLocalGenerator) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if g.a.localModelFallback == nil || g.in.fallbackOrigin == "" {
		return nil, errors.New("fallback: local subtree policy unavailable")
	}
	var result *schema.Message
	target := g.in.providerName + "/" + g.in.modelID
	requireTools := g.in.modelSource != "agent_pin"
	err := g.a.localModelFallback(ctx, g.in.routingRoot, g.in.fallbackOrigin, g.in.agent(), target, providers.RoutingFingerprint(g.in.prov), requireTools, func(p providers.Provider, modelID, token string, limit int) error {
		if err := checkModelRequest(target, limit, messages, opts); err != nil {
			return err
		}
		model, err := g.a.newModel(ctx, p, token, modelID)
		if err != nil {
			return err
		}
		invoke, err := g.a.bindHistoryGenerator(ctx, g.in, model, messages, opts)
		if err != nil {
			return err
		}
		result, err = invoke(ctx)
		return err
	})
	return result, err
}
