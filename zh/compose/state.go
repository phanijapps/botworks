// Piece types: the brick shape, the lifecycle states, and the per-piece
// record the plate keeps. The state machine that drives them is piece.go.

package compose

import (
	"context"
	"errors"
	"sync"
)

// State is a piece's lifecycle state.
type State int

const (
	// Sleeping is the state while mounted and waiting for its needs.
	Sleeping State = iota
	// Loading is the state while On runs.
	Loading
	// Active is the state once On has succeeded.
	Active
	// Unloading is the state while its effects are withdrawn.
	Unloading
	// Failed is the state once On has errored. Not retried until needs move.
	Failed
)

// String names the state for diagnostics and tests.
func (s State) String() string {
	switch s {
	case Sleeping:
		return "sleeping"
	case Loading:
		return "loading"
	case Active:
		return "active"
	case Unloading:
		return "unloading"
	case Failed:
		return "failed"
	}
	return "unknown"
}

// Piece is the three-part brick shape. Every capability mounted on the
// plate implements exactly this; the plate runs the lifecycle.
type Piece interface {
	// Name identifies the piece on the plate (unique per mount).
	Name() string
	// Needs lists the slots this piece waits for. It activates only once
	// every one is provided, and deactivates when any is withdrawn.
	Needs() []Binding
	// On turns the piece on. It reads its dependencies through view (the
	// committed bindings it activated against) and registers everything it
	// installs through scope so the plate can undo it. The returned undo
	// covers anything that is not a plate effect (a stopped goroutine, a
	// closed listener); it may be nil. A non-nil error fails the load:
	// every effect already registered is undone and the piece reports Failed.
	On(ctx context.Context, view View, scope *Scope) (undo func(), err error)
}

// View is a piece's committed read of the world: the bindings it activated
// against, frozen at activation and stable for its whole life — teardown
// included, which is the moment it matters most. Use the typed Value to
// read a slot's value; a piece never type-asserts.
type View interface {
	// Get returns the provider identity bound to s at activation.
	// ok is false only for a slot that is not in the piece's Needs.
	Get(s Binding) (uid ProviderID, ok bool)
}

// committedBinding is one slot's resolved provider in a piece's view:
// its identity and the value frozen at activation.
type committedBinding struct {
	uid   ProviderID
	value any
}

// ErrNotSatisfied is returned by Wait when the piece is Sleeping: its
// needs are not all provided, so nothing is in flight to wait for.
var ErrNotSatisfied = errors.New("compose: piece needs not satisfied")

// PieceState is the plate's record of one mounted piece: lifecycle, scope,
// view, and whether a transition goroutine is in flight.
type PieceState struct {
	plate *Plate
	spec  Piece

	mu        sync.Mutex
	state     State
	err       error
	scope     *Scope
	own       func()             // the piece's non-effect undo, run after the scope's
	cancel    context.CancelFunc // ends the piece's ctx at teardown
	committed map[Binding]committedBinding
	target    targetDigest // provider ids of the needs, in Needs order
	targetSet bool         // whether target has ever been computed
	failedAt  targetDigest // the target at which the last failure happened
	startedAt targetDigest // the target the in-flight transition was claimed for
	inflight  bool
	retired   bool // unmounted: no new transition may start

	// settled is closed and replaced whenever a transition lands, so
	// waiters wake without polling.
	settled chan struct{}
}

// pieceView is the committed view handed to On. It reports only the
// bindings the piece activated against — a value replaced mid-life is
// never observed through it.
type pieceView struct {
	committed map[Binding]committedBinding
}

func (v *pieceView) Get(b Binding) (ProviderID, bool) {
	c, ok := v.committed[b]
	return c.uid, ok
}

// Value reads slot s through the committed view: the value frozen at
// activation and the provider that supplied it. It never consults the
// live slot, so a provider that withdrew mid-teardown cannot make the
// piece's own teardown read a replacement it never activated against.
func Value[T any](v View, s *Slot[T]) (T, ProviderID, bool) {
	pv, ok := v.(*pieceView)
	if !ok {
		var zero T
		return zero, 0, false
	}
	c, ok := pv.committed[s]
	if !ok {
		var zero T
		return zero, 0, false
	}
	val, ok := c.value.(T)
	if !ok {
		var zero T
		return zero, 0, false
	}
	return val, c.uid, true
}
