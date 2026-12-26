package eino

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

// legacySteering is what rides the legacy loop's requests at its safe
// boundary: after the previous step's tool exchange, before the next request
// is sent. That boundary carries the require-tool-use nudge and any accepted
// user steering, and records what the provider did with each instruction.
type legacySteering struct {
	a        *Adapter
	in       runInput
	queue    string
	dispatch *steeringDispatch
	emit     emitFunc
}

func newLegacySteering(a *Adapter, in runInput, emit emitFunc) *legacySteering {
	return &legacySteering{a: a, in: in, queue: steerQueueKey(in.sessionID, in.admission), dispatch: &steeringDispatch{a: a, in: in, pending: make(map[*schema.Message]steeringEntry)}, emit: emit}
}

// beforeRequest appends the pending nudge and the accepted steering to the
// request. Steering rows are written before the model reads them; a failed
// write puts the instructions back and fails the step, so nothing is
// delivered without a record. Children never receive user steering.
func (l *legacySteering) beforeRequest(ctx context.Context, msgs, childMsgs []*schema.Message, pendingNudge *string) ([]*schema.Message, []*schema.Message, error) {
	if *pendingNudge != "" {
		msgs = append(msgs, schema.UserMessage(*pendingNudge))
		if l.in.isChild {
			childMsgs = append(childMsgs, schema.UserMessage(*pendingNudge))
		}
		*pendingNudge = ""
	}
	if l.in.isChild {
		return msgs, childMsgs, nil
	}
	entries := l.a.steers.Drain(l.queue)
	if len(entries) == 0 {
		return msgs, childMsgs, nil
	}
	if err := l.a.st.AppendSteering(ctx, steeringBatch(l.in, entries)); err != nil {
		l.a.steers.restore(l.queue, entries)
		return msgs, childMsgs, fmt.Errorf("engine: cannot save user steering; no steering was delivered: %w", err)
	}
	l.dispatch.prepare(entries)
	for _, entry := range entries {
		msgs = append(msgs, entry.message)
	}
	if l.emit != nil {
		l.emit(domain.EventAgentStep, "engine: user steered the run — message injected before this model call")
	}
	return msgs, childMsgs, nil
}

// dispatched records that the request about to be sent carries the exact
// instructions; observe records the provider's answer once it returns.
func (l *legacySteering) dispatched(ctx context.Context, msgs []*schema.Message) {
	l.dispatch.dispatched(ctx, msgs)
}

func (l *legacySteering) observe(ctx context.Context, msgs []*schema.Message, success bool) {
	l.dispatch.observe(ctx, msgs, success)
}

// settle resolves entries the run leaves behind; see steeringDispatch.settle.
func (l *legacySteering) settle(ctx context.Context) { l.dispatch.settle(ctx) }
