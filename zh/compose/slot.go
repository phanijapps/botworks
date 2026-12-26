// Typed slots: the named sockets pieces ask for by name.
//
// A Slot[T] is one typed socket. What sits behind it can change: a value
// is provided under a fresh ProviderID, and consumers compare provider
// identity, never value equality — a binding re-provided by a different
// provider counts as a change even when the new value equals the old one.
// Providing is itself a reversible effect: withdrawing a binding is
// tracked, notified, and paired with its accumulator entry so a provider's
// withdraw() runs it before anything else.

package compose

import (
	"errors"
	"sync"
)

// ProviderID identifies one provision of a slot. It is fresh per
// registration and never reused, which is what makes "the provider
// changed" detectable by comparing ids alone. Zero means unbound.
type ProviderID uint64

// Binding is the type-erased view of a slot: what a piece lists in Needs
// and what the plate notifies. Slot[T] implements it; *Slot[T] values go
// straight into a Needs slice.
type Binding interface {
	uidOf() ProviderID
}

// snapshottable is implemented by Slot[T]: the plate uses it at
// activation to freeze the value a consumer activated against.
type snapshottable interface {
	snapshot() any
}

var (
	// ErrSlotTaken is returned when a second provider tries to bind a
	// slot that already has one. The existing binding is untouched.
	ErrSlotTaken = errors.New("compose: slot already provided")
	// ErrScopeClosed is returned when a provision is attempted on a scope
	// that has begun closing. Reported, never a silent no-op binding.
	ErrScopeClosed = errors.New("compose: scope is closed")
)

// Slot is a typed socket holding at most one binding at a time. Create
// slots with NewSlot so consumers can declare them in Needs.
type Slot[T any] struct {
	plate *Plate
	mu    sync.Mutex
	value T
	uid   ProviderID
}

// NewSlot declares a typed socket on the plate. A package-level function
// rather than a method: Go methods cannot have their own type parameters.
func NewSlot[T any](p *Plate) *Slot[T] {
	return &Slot[T]{plate: p}
}

// Provide binds v to the slot under a fresh provider id, registered on
// scope, and returns the disposer that withdraws it. Fails with
// ErrSlotTaken — leaving the existing binding intact and registering
// nothing — when the slot is already bound; with ErrScopeClosed when the
// scope is closing. Both providing and withdrawing notify the consumers
// that declare this slot.
func (s *Slot[T]) Provide(scope *Scope, v T) (Disposer, error) {
	if !scope.Alive() {
		return nil, ErrScopeClosed
	}
	var taken bool
	entry, d := scope.effect(func(e *undoEntry) (func(), func(*undoEntry)) {
		// Runs under the plate lock: the check and the bind are atomic.
		s.mu.Lock()
		if s.uid != 0 {
			s.mu.Unlock()
			taken = true
			e.refused = true
			return nil, nil
		}
		// p.mu is already held by effect() for this do: increment in place.
		s.plate.nextUID++
		s.uid = ProviderID(s.plate.nextUID)
		s.value = v
		s.mu.Unlock()
		return func() {
				s.mu.Lock()
				var zero T
				s.value, s.uid = zero, 0
				s.mu.Unlock()
				s.plate.notifySlot(s)
			}, func(e *undoEntry) {
				// Pair the provision with its entry: withdraw() runs this
				// undo first, before any other effect the scope registered.
				scope.binds(s, e)
				s.plate.notifySlot(s)
			}
	})
	if entry == nil {
		// effect() refused: the scope died between the Alive() fast path
		// and the locked registration (report ErrScopeClosed — never a
		// no-op disposer the caller would read as a successful bind), or
		// the slot was taken.
		if taken {
			return nil, ErrSlotTaken
		}
		return nil, ErrScopeClosed
	}
	return d, nil
}

// Get returns the current binding and the provider that installed it.
func (s *Slot[T]) Get() (v T, uid ProviderID, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value, s.uid, s.uid != 0
}

// uidOf reports the current provider id; zero means unbound.
func (s *Slot[T]) uidOf() ProviderID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uid
}

// snapshot returns the current value boxed, or nil when unbound. Taken
// at a consumer's activation and frozen in its committed view.
func (s *Slot[T]) snapshot() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uid == 0 {
		return nil
	}
	return s.value
}
