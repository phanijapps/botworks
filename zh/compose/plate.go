// The Plate: one per harness. It owns the registry of mounted pieces and
// the lock that orders effects. Created with New; pieces mount through
// Mount/Unmount (piece.go).
//
// Locking rule, in one place: p.mu guards effect registration (so
// effects apply in a well-defined order) and the piece map. Caller code
// — do and undo — never runs under p.mu except do in Effect, which must
// be atomic with its registration; undos and after hooks run outside it.

package compose

import "sync"

// Plate is the socket plate. Create one with New. This file holds the
// plate and the lock that orders effects; the lifecycle is piece.go.
type Plate struct {
	mu      sync.Mutex
	root    *Scope // outlives every piece; for wiring and tests
	nextUID uint64 // provider ids, never reused
	pieces  map[string]*PieceState
	// retiring holds pieces removed by Unmount whose teardown is still in
	// flight. drain must see them: a dependent being unmounted concurrently
	// with its provider is still reading the provider's other effects.
	// Pruned when WaitTornDown returns.
	retiring []*PieceState
}

// New returns an empty plate.
func New() *Plate {
	p := &Plate{}
	p.root = p.Scope()
	return p
}

// Root returns the plate's root scope: the one that outlives every
// piece. For callers that are not a piece (wiring, tests) that need to
// register a reversible mutation or hold a provisional slot binding.
// Pieces must use the scope their On receives, never this.
func (p *Plate) Root() *Scope { return p.root }
