// Package piece is the agent engine (the Eino adapter) as a compose
// piece — the third brick on the plate, and the first one that is a hub
// rather than a leaf. It lives with its engine (engines/eino): it is the one
// code that calls the constructor, and it publishes the engine on the seam
// (`zh/domain.AgentEngine`), so no shard ever names the concrete type.
//
// The engine is configured through ~13 ordered setters, several of which
// depend on values derived mid-sequence (the model catalog, the input
// budget). That procedure is WIRING, and wiring belongs to the composition
// root — so this piece does not re-enact it. It takes a Configure callback
// and owns what the plate is actually for: the engine's LIFECYCLE. On runs
// Configure exactly once, before publication; Off withdraws the slot after
// every consumer has drained.
//
// On  = einoengine.New(deps) → Configure(eng) → publish it on the seam-typed slot.
// Off = the scope withdraws the binding; consumers drain first. The adapter
//
//	holds no OS resource to release: its goroutines end with run
//	cancellation, which daemon shutdown already drives through the
//	context. So the piece has no own-undo — and says so rather than
//	inventing a close it does not need.
//
// Imports compose + engine/eino (+ the four types New takes) only. Never
// other pieces, never the composition root.
package piece

import (
	"context"
	"fmt"
	"zbot/zh/domain"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/compose"
	"zbot/zh/eventbus"
)

// Engine is the piece.
type Engine struct {
	// Deps are the adapter's constructor dependencies, resolved by the
	// composition root.
	Deps Deps
	// Configure applies the ordered, FALLIBLE prefix of the engine's
	// configuration (the steps that validate, like SetLoop, and the ones
	// that derive values the root needs back — the catalog, the budget).
	// It runs inside On, after construction and before publication. The
	// root applies the remaining non-fallible setters (MCP plane, ward
	// binder, history admission, evidence review, admission policies)
	// AFTER publication, before the listener starts — so today the only
	// slot reader, the root itself, never sees a half-configured engine.
	// Configure is for setters and object construction ONLY: anything
	// reversible must register on the root, not here.
	//
	// Forward condition: the first piece that declares Needs("engine")
	// would mount against whatever state the engine has at that moment.
	// Before that lands, move those seven setters into this recipe.
	Configure func(eng *einoengine.Adapter) error
	// Slot publishes the live engine on activation, as the seam. Create it
	// with compose.NewSlot[domain.AgentEngine](plate, "engine"): consumers
	// (the intent and recovery pieces) know the seam, never this engine.
	Slot *compose.Slot[domain.AgentEngine]
}

// Deps mirrors einoengine.New's parameters exactly.
type Deps struct {
	ProviderStore einoengine.ProviderStore
	Store         *store.Store
	Bus           *eventbus.Bus
	Tools         domain.Provider
	Snapshot      func() registry.Snapshot
}

// Name identifies the piece on the plate.
func (p *Engine) Name() string { return "engine" }

// Needs is empty: the dependencies arrive as values in Deps rather than
// through slots, because the root resolves them in a fixed order and the
// engine must be fully built before anything may read it.
func (p *Engine) Needs() []compose.Binding { return nil }

// On constructs, configures and publishes the engine.
func (p *Engine) On(ctx context.Context, _ compose.View, s *compose.Scope) (func(), error) {
	if p.Slot == nil {
		return nil, fmt.Errorf("enginepiece: no slot configured")
	}
	if !s.Alive() {
		return nil, compose.ErrScopeClosed
	}

	eng := einoengine.New(p.Deps.ProviderStore, p.Deps.Store, p.Deps.Bus, p.Deps.Tools, p.Deps.Snapshot)
	if p.Configure != nil {
		if err := p.Configure(eng); err != nil {
			return nil, fmt.Errorf("enginepiece: configure: %w", err)
		}
	}
	if _, err := p.Slot.Provide(s, eng); err != nil {
		return nil, fmt.Errorf("enginepiece: publish: %w", err)
	}
	return nil, nil
}
