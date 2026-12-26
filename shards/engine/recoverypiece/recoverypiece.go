// Package recoverypiece is research-run recovery as a compose piece — the
// synthesis service, the independent evidence reviewer, and the guards
// that let a stalled or failed research run be completed truthfully.
//
// It is a CONSUMER piece like intentpiece: it Needs the engine, memory and
// registry slots, reads them through the committed view, and hands them to
// the root's Configure recipe. Unlike the pieces before it, it has a real
// Off: the synthesis service runs worker goroutines, and the piece's own
// undo is Service.Shutdown — cancel in-flight recoveries, wait for the
// workers, bounded — so an unmounted piece never leaves a goroutine behind.
//
// What the recipe does (and why it stays in the root): it applies the
// engine's recovery-facing setters (history admission, evidence reviewer,
// local-model fallback, restricted admission) and builds the service. That
// is wiring over a dozen dependencies the root resolves; this file owns
// the lifecycle. See engines/eino/piece / intentpiece for the same seam.
//
// The piece publishes the *synthesis.Service on the "recovery" slot. It
// deliberately does NOT take the HTTP server: the server is wired to the
// service by the root AFTER mount (server.SetSynthesisService), so the
// piece never reaches into the transport layer.
//
// Imports compose + synthesis (+ the types the view yields). Never another
// piece, never the composition root.
package recoverypiece

import (
	"context"
	"fmt"
	"time"
	"zbot/zh/domain"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/synthesis"
	"zbot/zh/compose"
)

// Slots are the typed sockets this piece consumes, declared by the root.
type Slots struct {
	Engine   *compose.Slot[domain.AgentEngine]
	Memory   *compose.Slot[domain.MemoryStore]
	Registry *compose.Slot[*registry.Registry]
}

// Deps is everything the recipe needs that is not a piece; the root
// fills it and the piece hands it to Configure untouched. It is generic
// so the recipe receives the root's own typed struct — no type asserts.
type Deps[D any] struct {
	Raw D
}

// Live is what the piece reads through its committed view at activation.
type Live struct {
	Engine   domain.AgentEngine
	Memory   domain.MemoryStore
	Registry *registry.Registry
}

// Piece is research-run recovery on the plate.
type Piece[D any] struct {
	Slots     Slots
	Deps      Deps[D]
	Slot      *compose.Slot[*synthesis.Service]
	Configure func(live Live, deps Deps[D]) (svc *synthesis.Service, err error)
	// Log receives Shutdown errors (a worker that did not drain in the
	// grace window). Nil means drop them.
	Log func(err error)
}

// Name identifies the piece on the plate.
func (p *Piece[D]) Name() string { return "recovery" }

// Needs lists the three slots, in the order On reads them back.
func (p *Piece[D]) Needs() []compose.Binding {
	return []compose.Binding{p.Slots.Engine, p.Slots.Memory, p.Slots.Registry}
}

// On reads the live providers through the view, runs Configure, and
// publishes the service. The returned undo is the service's Shutdown.
func (p *Piece[D]) On(ctx context.Context, view compose.View, s *compose.Scope) (func(), error) {
	if p.Slot == nil || p.Configure == nil {
		return nil, fmt.Errorf("recoverypiece: slot and configure are required")
	}
	if !s.Alive() {
		return nil, compose.ErrScopeClosed
	}
	live := Live{
		Engine:   read(view, p.Slots.Engine),
		Memory:   read(view, p.Slots.Memory),
		Registry: read(view, p.Slots.Registry),
	}
	if live.Engine == nil || live.Memory == nil || live.Registry == nil {
		return nil, fmt.Errorf("recoverypiece: a needed slot is not in the committed view")
	}
	svc, err := p.Configure(live, p.Deps)
	if err != nil {
		return nil, fmt.Errorf("recoverypiece: configure: %w", err)
	}
	if _, err := p.Slot.Provide(s, svc); err != nil {
		p.shutdown(svc)
		return nil, fmt.Errorf("recoverypiece: publish: %w", err)
	}
	// Off: cancel in-flight recoveries and wait for the workers, bounded.
	// This is a real undo — the service owns goroutines.
	return func() { p.shutdown(svc) }, nil
}

// shutdown is the bounded teardown the daemon used to run at exit; it now
// runs at Off. A timeout means a worker is still draining and is reported,
// never swallowed. The context is the teardown's own, never a request's.
func (p *Piece[D]) shutdown(svc *synthesis.Service) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace) // ctx-ok: teardown barrier; a request ctx could let a provider vanish under live workers
	defer cancel()
	if err := svc.Shutdown(ctx); err != nil && p.Log != nil {
		p.Log(fmt.Errorf("recoverypiece: synthesis shutdown (a worker may still be draining): %w", err))
	}
}

// shutdownGrace bounds how long Off waits for synthesis workers to drain.
const shutdownGrace = 5 * time.Second

// read returns the value a slot bound at this activation, or its zero.
func read[T any](view compose.View, s *compose.Slot[T]) T {
	v, _, ok := compose.Value(view, s)
	if !ok {
		var zero T
		return zero
	}
	return v
}
