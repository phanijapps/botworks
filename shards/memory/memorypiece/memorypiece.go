// Package memorypiece is Alaya (memory + knowledge core) as a compose
// piece — the second brick on the plate, and the proof that a cgo-backed,
// file-owning subsystem turns on and off cleanly without touching it.
//
// On  = alaya.Open(dir, {Bus, EmbeddingDim}), apply the recall settings,
//
//	publish the live *alaya.System on the slot.
//
// Off = the scope withdraws the slot binding (consumers drain first),
//
//	then the piece's own undo closes the database. A closed LadybugDB
//	releases its file lock, so a remount — or a different process —
//	can open the same directory.
//
// The alaya package is untouched. Consumers keep receiving the concrete
// *alaya.System, exactly as before; they just resolve it through the slot
// instead of a local variable.
//
// Imports compose + alaya (+ domain for the settings types) only. Never
// other pieces, never the composition root.
//
// Deliberately NOT done in On: alaya.SetExtensionDir is a package global.
// A piece must not mutate process-level state it cannot undo, so the
// composition root sets it before the plate mounts anything.
package memorypiece

import (
	"context"
	"fmt"

	"zbot/shard/memory/alaya"
	"zbot/zh/compose"
	"zbot/zh/domain"
)

// Memory is the piece.
type Memory struct {
	// Dir is the resolved data directory (alaya.DataDir — the one
	// sanctioned resolver; the piece does not re-resolve).
	Dir string
	// Options are passed to alaya.Open verbatim (Bus, EmbeddingDim).
	Options alaya.Options
	// Recall configures hybrid recall after open. Zero-valued fields are
	// forwarded as-is: ConfigureRecall documents its own defaults.
	Recall domain.RecallSettings
	// Slot publishes the live *alaya.System on activation. Create it with
	// compose.NewSlot[*alaya.System](plate).
	Slot *compose.Slot[*alaya.System]
	// StoreSlot, when set, also publishes the system as the memory
	// CONTRACT (domain.MemoryStore) — for composers wiring pieces that
	// take the contract (the engine shard's intent/recovery pieces, 05)
	// without a downcast. Same object as Slot.
	StoreSlot *compose.Slot[domain.MemoryStore]
	// Log receives Close errors. A failed LadybugDB close means the file
	// lock may not be released and the next start fails "database locked" —
	// never swallow that silently. Nil means drop them.
	Log func(err error)
	// Capabilities, when set, receives the system's two capabilities (memory,
	// knowledge) at On — the planes derive their rosters and prompts from
	// the registry; the account of these tools is the shard's (15).
	Capabilities *domain.CapabilityRegistry

	// Open is the constructor seam; nil means alaya.Open. Tests inject
	// alaya.OpenInMemory so the piece's guarantees are proven without
	// cgo or a LadybugDB download.
	Open func(dir string, opts alaya.Options) (*alaya.System, error)
}

// Name identifies the piece on the plate.
func (p *Memory) Name() string { return "memory" }

// Needs is empty: memory is a root provider. It takes the bus through
// Options rather than a slot so the piece stays a leaf.
func (p *Memory) Needs() []compose.Binding { return nil }

// On opens the memory system and publishes it. Any failure closes what
// was opened, so a failed On leaves nothing behind — most importantly it
// releases the database file lock.
func (p *Memory) On(ctx context.Context, _ compose.View, s *compose.Scope) (func(), error) {
	if p.Slot == nil {
		return nil, fmt.Errorf("memorypiece: no slot configured")
	}
	if !s.Alive() {
		return nil, compose.ErrScopeClosed
	}

	open := p.Open
	if open == nil {
		open = alaya.Open
	}
	sys, err := open(p.Dir, p.Options)
	if err != nil {
		return nil, fmt.Errorf("memorypiece: open: %w", err)
	}

	sys.ConfigureRecall(p.Recall)

	if _, err := p.Slot.Provide(s, sys); err != nil {
		p.closeLogged(sys)
		return nil, fmt.Errorf("memorypiece: publish: %w", err)
	}
	if p.StoreSlot != nil {
		if _, err := p.StoreSlot.Provide(s, domain.MemoryStore(sys)); err != nil {
			p.closeLogged(sys)
			return nil, fmt.Errorf("memorypiece: publish contract: %w", err)
		}
	}
	// The memory and knowledge capabilities, published by the piece that
	// implements them (15): the planes read these; the root names nothing.
	if p.Capabilities != nil {
		for _, c := range sys.Capabilities(domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"}) {
			p.Capabilities.Publish(c)
		}
	}

	// The slot binding is a scope effect (undone by the scope). The
	// database is not a plate effect, so closing it is the piece's own
	// undo. It runs after the scope's withdrawal — consumers have drained.
	return func() { p.closeLogged(sys) }, nil
}

// closeLogged closes the system and reports a failure: an unreleased
// LadybugDB lock is the one Close error an operator must hear about.
func (p *Memory) closeLogged(sys *alaya.System) {
	if err := sys.Close(); err != nil && p.Log != nil {
		p.Log(fmt.Errorf("memorypiece: close (the database lock may not be released): %w", err))
	}
}
