package compose

import (
	"sync"
	"sync/atomic"
	"testing"
)

// ok is the test helper for an effect with an undo and no after hook.
func ok(undo func()) (func(), func()) { return undo, nil }

func TestDisposerFiresOnce(t *testing.T) {
	p := New()
	var undos atomic.Int32
	d := p.Root().Effect(func() (func(), func()) { return ok(func() { undos.Add(1) }) })
	d()
	d()
	if got := undos.Load(); got != 1 {
		t.Fatalf("undo ran %d times, want 1", got)
	}
}

func TestLIFOWithinOneScope(t *testing.T) {
	p := New()
	var order []string
	s := p.Scope()
	s.Effect(func() (func(), func()) { return ok(func() { order = append(order, "A") }) })
	s.Effect(func() (func(), func()) { return ok(func() { order = append(order, "B") }) })
	s.Effect(func() (func(), func()) { return ok(func() { order = append(order, "C") }) })
	s.close()
	if len(order) != 3 || order[0] != "C" || order[1] != "B" || order[2] != "A" {
		t.Fatalf("undo order %v, want [C B A]", order)
	}
}

// TestIndependentScopes: closing one scope leaves another's effects live
// and functional — recovery exactness at the effect level.
func TestIndependentScopes(t *testing.T) {
	p := New()
	var aLive, bLive atomic.Bool
	aLive.Store(true)
	bLive.Store(true)
	sa := p.Scope()
	sa.Effect(func() (func(), func()) { return ok(func() { aLive.Store(false) }) })
	sb := p.Scope()
	sb.Effect(func() (func(), func()) { return ok(func() { bLive.Store(false) }) })
	sa.close()
	if aLive.Load() {
		t.Fatal("scope A's effect still live after close")
	}
	if !bLive.Load() {
		t.Fatal("scope B's effect was undone by A's close — scopes are not independent")
	}
	sb.close()
	if bLive.Load() {
		t.Fatal("scope B's effect still live after its own close")
	}
}

func TestSingleDisposerLeavesSiblings(t *testing.T) {
	p := New()
	var x, y atomic.Bool
	x.Store(true)
	y.Store(true)
	s := p.Scope()
	dx := s.Effect(func() (func(), func()) { return ok(func() { x.Store(false) }) })
	s.Effect(func() (func(), func()) { return ok(func() { y.Store(false) }) })
	dx()
	if x.Load() {
		t.Fatal("x not undone")
	}
	if !y.Load() {
		t.Fatal("y undone by x's disposer")
	}
	s.close()
	if y.Load() {
		t.Fatal("y not undone by scope close")
	}
}

func TestDeadScopeRefusesEffects(t *testing.T) {
	p := New()
	s := p.Scope()
	s.close()
	var ran atomic.Bool
	d := s.Effect(func() (func(), func()) { ran.Store(true); return nil, nil })
	if ran.Load() {
		t.Fatal("do ran under a dead scope")
	}
	d() // must be a harmless no-op
}

func TestNilUndoIsFine(t *testing.T) {
	p := New()
	d := p.Root().Effect(func() (func(), func()) { return nil, nil })
	d()
}

// TestAfterRunsOutsideLock: the after hook may call back into the plate.
func TestAfterRunsOutsideLock(t *testing.T) {
	p := New()
	var inAfter atomic.Bool
	p.Root().Effect(func() (func(), func()) {
		return nil, func() { p.Root().Effect(func() (func(), func()) { inAfter.Store(true); return nil, nil }) }
	})
	if !inAfter.Load() {
		t.Fatal("after did not run")
	}
}

// TestWithdrawRunsOnlyBindings — the drain rule's first half. A scope
// with one binding and one other effect: withdraw undoes the binding
// and leaves the other effect live for close.
func TestWithdrawRunsOnlyBindings(t *testing.T) {
	p := New()
	s := p.Scope()
	var other atomic.Bool
	other.Store(true)
	s.Effect(func() (func(), func()) { return ok(func() { other.Store(false) }) })
	// Pair a binding by hand (Slot.Provide does this in 1.3).
	e, _ := s.effect(func(e *undoEntry) (func(), func(*undoEntry)) { return func() {}, nil })
	var bound atomic.Bool
	bound.Store(true)
	e.undo = func() { bound.Store(false) }
	s.binds(Binding(nil), e)
	s.withdraw()
	if bound.Load() {
		t.Fatal("withdraw did not undo the binding")
	}
	if !other.Load() {
		t.Fatal("withdraw undid a non-binding effect — drain-before-withdraw would see nothing left to serve teardown")
	}
	s.close()
	if other.Load() {
		t.Fatal("close did not undo the remaining effect")
	}
}

// TestConcurrentDisposalUnderRace: 100 effects, each disposed from two
// goroutines racing the scope's close. Every undo runs exactly once.
func TestConcurrentDisposalUnderRace(t *testing.T) {
	p := New()
	var undos atomic.Int32
	s := p.Scope()
	var ds []Disposer
	for i := 0; i < 100; i++ {
		ds = append(ds, s.Effect(func() (func(), func()) { return ok(func() { undos.Add(1) }) }))
	}
	var wg sync.WaitGroup
	for _, d := range ds {
		wg.Add(2)
		go func(d Disposer) { defer wg.Done(); d() }(d)
		go func(d Disposer) { defer wg.Done(); d() }(d)
	}
	wg.Add(1)
	go func() { defer wg.Done(); s.close() }()
	wg.Wait()
	if got := undos.Load(); got != 100 {
		t.Fatalf("undos ran %d times, want exactly 100", got)
	}
}
