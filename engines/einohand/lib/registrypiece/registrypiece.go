// Package registrypiece is the config registry as a compose piece: the
// first real adoption of the plate, and the proof that a subsystem can be
// turned on and off cleanly without touching its internals.
//
// On  = load the config tree once, then watch it for hot-reload.
// Off = stop the watcher (and its goroutines), leaving the last snapshot
//
//	readable for anyone still holding it — the registry's own contract.
//
// The piece wraps the existing shards/engine/registry package unchanged. It
// exists so the daemon's mount list can treat the registry like every
// other capability, and so the plate's guarantees (a failed On leaves
// nothing behind; Off undoes On exactly) apply to the config plane too.
//
// Imports compose + registry only. Never other pieces, never the composition root.
package registrypiece

import (
	"context"
	"fmt"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/compose"
)

// Stop stops the hot-reload watcher and its goroutines. It is the piece's
// own undo for the watcher, which is not a plate effect.
type Stop func()

// Watcher is the seam over the registry's fsnotify watcher: start a
// hot-reload watcher on dirs and return how to stop it. The default is
// the real registry.Watch; tests inject an in-process stand-in so the
// plate's guarantees (ordering, drain, recovery) are proven without a
// kernel inotify budget, and one integration test exercises the real one.
type Watcher func(ctx context.Context, dirs registry.Dirs) (Stop, error)

// Registry is the piece. The registry it owns is created in On and exposed
// through the slot, so consumers resolve it by name rather than by import.
type Registry struct {
	// Dirs is the resolved config tree to load and watch.
	Dirs registry.Dirs
	// Log receives per-file load errors (never fatal: the registry loads
	// what it can and isolates bad files). Nil means drop them.
	Log func(err error)

	// Slot is where the live *registry.Registry is published on activation.
	// Create it with compose.NewSlot[*registry.Registry](plate).
	Slot *compose.Slot[*registry.Registry]
	// Watch starts the hot-reload watcher. Nil means the real fsnotify
	// watcher (registry.Watch). Tests inject a stand-in.
	Watch Watcher
}

// Name identifies the piece on the plate.
func (p *Registry) Name() string { return "registry" }

// Needs is empty: the registry is a root provider — it depends on nothing.
func (p *Registry) Needs() []compose.Binding { return nil }

// On loads the config tree and starts the watcher, publishing the live
// registry on the slot. Every error path undoes what it already did, so a
// failed On leaves nothing behind.
func (p *Registry) On(ctx context.Context, _ compose.View, s *compose.Scope) (func(), error) {
	// Validate configuration before touching the filesystem or fsnotify:
	// a misconfigured piece must not spin up a watcher only to close it.
	if p.Slot == nil {
		return nil, fmt.Errorf("registrypiece: no slot configured")
	}
	if !s.Alive() {
		return nil, compose.ErrScopeClosed
	}

	reg := registry.New()
	if _, errs := reg.LoadAll(p.Dirs); len(errs) > 0 && p.Log != nil {
		for _, e := range errs {
			p.Log(&e)
		}
	}

	watch := p.Watch
	if watch == nil {
		watch = func(ctx context.Context, dirs registry.Dirs) (Stop, error) {
			w, err := reg.Watch(ctx, dirs)
			if err != nil {
				return nil, err
			}
			return w.Close, nil
		}
	}
	stop, err := watch(ctx, p.Dirs)
	if err != nil {
		return nil, fmt.Errorf("registrypiece: watch: %w", err)
	}
	if _, err := p.Slot.Provide(s, reg); err != nil {
		stop()
		return nil, fmt.Errorf("registrypiece: publish: %w", err)
	}

	// The slot binding is a scope effect (undone by the scope). The watcher
	// is not a plate effect, so stopping it is the piece's own undo.
	return func() { stop() }, nil
}
