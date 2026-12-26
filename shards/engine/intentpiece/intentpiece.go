// Package intentpiece is the intent-analysis middleware as a compose piece
// — the first piece that NEEDS other pieces.
//
// Goal runs never go straight to the engine: they go through intent.Wrapper,
// which analyses the goal first (routing, wards, memory recall, the research
// intent), then drives the engine. This piece builds that wrapper and
// publishes it on the "goal_engine" slot as the engine goal runs use.
//
// It is the plate's first real CONSUMER. Its Needs are the registry, memory
// and engine slots, so it sleeps until all three are live, and tears down
// and re-forms if any of them is replaced — the reactive dependency the
// plate exists for. On activation it reads the three live values THROUGH THE
// COMMITTED VIEW and hands them, typed, to the root's Configure recipe.
//
// The recipe is wiring and stays in the composition root; this file owns
// the lifecycle. See engines/eino/piece for the same seam. Everything the recipe
// needs that is not a piece (config, store, bus, catalog, ward vault, the
// resource indexer) arrives as Deps from the root.
//
// Imports compose + intent + alaya + registry + domain (the engine
// seam the view yields). Never another piece, never the composition root.
package intentpiece

import (
	"context"
	"fmt"
	"zbot/zh/domain"

	"zbot/shard/engine/intent"
	"zbot/shard/engine/registry"
	"zbot/zh/compose"
)

// Slots are the typed sockets this piece consumes, declared by the root.
type Slots struct {
	Registry *compose.Slot[*registry.Registry]
	Memory   *compose.Slot[domain.MemoryStore]
	Engine   *compose.Slot[domain.AgentEngine]
}

// Deps is everything the recipe needs that is not a piece. The root fills
// it; the piece hands it to Configure untouched.
type Deps[D any] struct {
	Raw D
}

// Live is what the piece reads through its committed view at activation:
// the three providers it activated against, typed.
type Live struct {
	Registry *registry.Registry
	Memory   domain.MemoryStore
	Engine   domain.AgentEngine
}

// Piece is the intent middleware on the plate.
type Piece[D any] struct {
	Slots     Slots
	Deps      Deps[D]
	Slot      *compose.Slot[*intent.Wrapper]
	Configure func(live Live, deps Deps[D]) (wrapper *intent.Wrapper, undo func(), err error)
}

// Name identifies the piece on the plate.
func (p *Piece[D]) Name() string { return "intent" }

// Needs lists the three slots, in the order On reads them back.
func (p *Piece[D]) Needs() []compose.Binding {
	return []compose.Binding{p.Slots.Registry, p.Slots.Memory, p.Slots.Engine}
}

// On reads the live providers through the committed view, runs Configure,
// and publishes the wrapper. A failed Configure or publish runs the undo
// the recipe returned, so a failed On leaves nothing behind.
func (p *Piece[D]) On(ctx context.Context, view compose.View, s *compose.Scope) (func(), error) {
	if p.Slot == nil || p.Configure == nil {
		return nil, fmt.Errorf("intentpiece: slot and configure are required")
	}
	if !s.Alive() {
		return nil, compose.ErrScopeClosed
	}
	live := Live{
		Registry: read(view, p.Slots.Registry),
		Memory:   read(view, p.Slots.Memory),
		Engine:   read(view, p.Slots.Engine),
	}
	if live.Registry == nil || live.Memory == nil || live.Engine == nil {
		return nil, fmt.Errorf("intentpiece: a needed slot is not in the committed view")
	}
	wrapper, undo, err := p.Configure(live, p.Deps)
	if err != nil {
		if undo != nil {
			undo()
		}
		return nil, fmt.Errorf("intentpiece: configure: %w", err)
	}
	if _, err := p.Slot.Provide(s, wrapper); err != nil {
		if undo != nil {
			undo()
		}
		return nil, fmt.Errorf("intentpiece: publish: %w", err)
	}
	return undo, nil
}

// read returns the value a slot bound at this activation, or nil when the
// slot is not in the committed view (which cannot happen for a declared
// Need — the piece does not activate until every Need is provided).
func read[T any](view compose.View, s *compose.Slot[T]) T {
	v, _, ok := compose.Value(view, s)
	if !ok {
		var zero T
		return zero
	}
	return v
}
