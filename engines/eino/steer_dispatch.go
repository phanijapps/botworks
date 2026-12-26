package eino

import (
	"context"
	"sync"

	"github.com/cloudwego/eino/schema"
)

// steeringDispatch follows the exact user message objects placed in a model
// request. A saved transcript row alone never proves a request was sent.
//
// Lifecycle per instruction: queued → dispatched (included in a request
// handed to the model) → confirmed (a response was observed) or unknown
// (ambiguous provider failure). Instructions that never leave the queue are
// recorded undelivered by the run.
type steeringDispatch struct {
	// mu is held across the outcome write on purpose: it orders dispatched
	// before the terminal outcome for one submission even when a late pump
	// observe races the next call's dispatched.
	mu      sync.Mutex
	a       *Adapter
	in      runInput
	pending map[*schema.Message]steeringEntry
	sent    map[*schema.Message]bool
}

func (d *steeringDispatch) prepare(entries []steeringEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, entry := range entries {
		d.pending[entry.message] = entry
	}
}

// dispatched records, once per instruction, that its exact message is in the
// request about to be handed to the provider. It is called only after
// admission, so a prepared-but-refused request never claims dispatch.
func (d *steeringDispatch) dispatched(ctx context.Context, messages []*schema.Message) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, message := range messages {
		entry, ok := d.pending[message]
		if !ok || d.sent[message] || message.Role != schema.User || message.Content != entry.text {
			continue
		}
		if d.a.recordSteeringOutcome(context.WithoutCancel(ctx), d.in, entry.id, "dispatched") { // ctx-ok: the request is already leaving; record what was sent
			if d.sent == nil {
				d.sent = make(map[*schema.Message]bool)
			}
			d.sent[message] = true
		}
	}
}

// observe is called only after the provider invocation returns. A success
// confirms the response; an error cannot distinguish a rejected request from
// one processed remotely, so it stays unknown. An entry that never reached
// the provider (refused before invoke) is left alone here and settled as
// undelivered when the run ends.
func (d *steeringDispatch) observe(ctx context.Context, messages []*schema.Message, success bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	status := "unknown"
	if success {
		status = "confirmed"
	}
	for _, message := range messages {
		entry, ok := d.pending[message]
		if !ok || !d.sent[message] || message.Role != schema.User || message.Content != entry.text {
			continue
		}
		if d.a.recordSteeringOutcome(context.WithoutCancel(ctx), d.in, entry.id, status) { // ctx-ok: persist the observed outcome after cancellation
			delete(d.pending, message)
			delete(d.sent, message)
		}
	}
}

// settle resolves whatever the run leaves behind, truthfully: an instruction
// that was handed to the model but never got its outcome recorded is unknown,
// and one that never left (refused before invoke, or its record failed) is
// undelivered. Run-end drains only see the queue, not these entries.
func (d *steeringDispatch) settle(ctx context.Context) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for message, entry := range d.pending {
		status := "undelivered"
		if d.sent[message] {
			status = "unknown"
		}
		if d.a.recordSteeringOutcome(context.WithoutCancel(ctx), d.in, entry.id, status) { // ctx-ok: the run is over; record what happened
			delete(d.pending, message)
			delete(d.sent, message)
		}
	}
}
