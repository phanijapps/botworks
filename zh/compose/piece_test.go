package compose

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fake is a minimal piece: counts on/off, can fail, can block in On.
type fake struct {
	name  string
	needs []Binding
	fail  error
	block <-chan struct{}
	rec   func(string) // records its undo for ordering tests

	on, off atomic.Int32
}

func (f *fake) Name() string     { return f.name }
func (f *fake) Needs() []Binding { return f.needs }
func (f *fake) On(ctx context.Context, v View, s *Scope) (func(), error) {
	f.on.Add(1)
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.fail != nil {
		return nil, f.fail
	}
	return func() {
		f.off.Add(1)
		if f.rec != nil {
			f.rec(f.name + "-off")
		}
	}, nil
}

// providerPiece binds a slot in On and lets the test hook its undo.
type providerPiece struct {
	name         string
	slot         *Slot[int]
	afterProvide func() func()  // the piece's own undo
	extraEffect  func(s *Scope) // an additional scope effect, for ordering
}

func (pp *providerPiece) Name() string     { return pp.name }
func (pp *providerPiece) Needs() []Binding { return nil }
func (pp *providerPiece) On(ctx context.Context, v View, s *Scope) (func(), error) {
	if _, err := pp.slot.Provide(s, 42); err != nil {
		return nil, err
	}
	if pp.extraEffect != nil {
		pp.extraEffect(s)
	}
	return pp.afterProvide(), nil
}

// settleTimeout bounds how long tests wait for a transition to land.
const settleTimeout = 3 * time.Second

func waitState(t *testing.T, ps *PieceState, want State) {
	t.Helper()
	deadline := time.Now().Add(settleTimeout)
	for ps.State() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%s: state %s, want %s (err %v)", ps.spec.Name(), ps.State(), want, ps.Err())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPieceSleepsUntilNeedsProvided(t *testing.T) {
	p := New()
	dep := NewSlot[int](p)
	ps := p.Mount(&fake{name: "consumer", needs: []Binding{dep}})
	if ps.State() != Sleeping {
		t.Fatalf("state %s before any need, want sleeping", ps.State())
	}
	d, _ := dep.Provide(p.Root(), 7)
	defer d()
	waitState(t, ps, Active)
	if got := p.livePieces()[0].State(); got != Active {
		t.Fatalf("state %s", got)
	}
}

func TestPieceDeactivatesOnWithdrawal(t *testing.T) {
	p := New()
	dep := NewSlot[int](p)
	f := &fake{name: "consumer", needs: []Binding{dep}}
	ps := p.Mount(f)
	d, _ := dep.Provide(p.Root(), 7)
	waitState(t, ps, Active)
	d()
	waitState(t, ps, Sleeping)
	if f.off.Load() != 1 {
		t.Fatalf("undo ran %d times, want 1", f.off.Load())
	}
}

// TestPieceReactivatesOnNewProvider: equal value, new provider.
func TestPieceReactivatesOnNewProvider(t *testing.T) {
	p := New()
	dep := NewSlot[int](p)
	f := &fake{name: "consumer", needs: []Binding{dep}}
	ps := p.Mount(f)
	d1, _ := dep.Provide(p.Root(), 7)
	waitState(t, ps, Active)
	d1()
	waitState(t, ps, Sleeping)
	d2, _ := dep.Provide(p.Root(), 7)
	defer d2()
	waitState(t, ps, Active)
	if f.on.Load() != 2 {
		t.Fatalf("equal value from a new provider did not reactivate: on=%d", f.on.Load())
	}
}

func TestFailureIsStickyAndLeavesNothing(t *testing.T) {
	p := New()
	dep := NewSlot[int](p)
	var leaked atomic.Bool
	leaked.Store(true)
	bad := &failingPiece{name: "bad", leaked: &leaked, needs: []Binding{dep}}
	ps := p.Mount(bad)
	if ps.State() != Sleeping {
		t.Fatalf("a piece with an unmet need loaded: %s", ps.State())
	}
	d, _ := dep.Provide(p.Root(), 1)
	defer d()
	waitState(t, ps, Failed)
	if leaked.Load() {
		t.Fatal("a failed load left its registered effect behind")
	}
	time.Sleep(20 * time.Millisecond)
	if bad.onCalls.Load() != 1 {
		t.Fatalf("failed piece retried without an environment change: on=%d", bad.onCalls.Load())
	}
	d()
	waitState(t, ps, Sleeping)
	d2, _ := dep.Provide(p.Root(), 1)
	defer d2()
	waitState(t, ps, Failed)
	if bad.onCalls.Load() != 2 {
		t.Fatalf("retried %d times after a change, want 2 total", bad.onCalls.Load())
	}
}

type failingPiece struct {
	name    string
	needs   []Binding
	leaked  *atomic.Bool
	onCalls atomic.Int32
}

func (f *failingPiece) Name() string     { return f.name }
func (f *failingPiece) Needs() []Binding { return f.needs }
func (f *failingPiece) On(ctx context.Context, v View, s *Scope) (func(), error) {
	f.onCalls.Add(1)
	s.Effect(func() (func(), func()) { return func() { f.leaked.Store(false) }, nil })
	return nil, errors.New("boom")
}

// TestDrainBeforeWithdraw: bindings withdraw FIRST, dependents finish,
// and ONLY THEN does any other undo run — scope effects and own().
func TestDrainBeforeWithdraw(t *testing.T) {
	p := New()
	svc := NewSlot[int](p)
	var mu sync.Mutex
	var events []string
	rec := func(e string) { mu.Lock(); defer mu.Unlock(); events = append(events, e) }
	consumer := &fake{name: "consumer", needs: []Binding{svc}, rec: rec}
	p.Mount(consumer)
	provider := &providerPiece{
		name: "provider", slot: svc,
		extraEffect:  func(s *Scope) { s.Effect(func() (func(), func()) { return func() { rec("scope-effect-undo") }, nil }) },
		afterProvide: func() func() { return func() { rec("own-undo") } },
	}
	p.Mount(provider)
	waitState(t, p.livePieces()[0], Active)
	waitState(t, p.livePieces()[1], Active)
	if err := p.Unmount(context.Background(), "provider"); err != nil {
		t.Fatal(err)
	}
	waitState(t, pieceByName(p, "consumer"), Sleeping)
	mu.Lock()
	defer mu.Unlock()
	want := []string{"consumer-off", "scope-effect-undo", "own-undo"}
	if len(events) != len(want) || events[0] != want[0] || events[1] != want[1] || events[2] != want[2] {
		t.Fatalf("teardown order %v, want %v (bindings → drain → other effects → own)", events, want)
	}
}

func pieceByName(p *Plate, n string) *PieceState {
	for _, ps := range p.livePieces() {
		if ps.spec.Name() == n {
			return ps
		}
	}
	return nil
}

func TestInertiaMidTransitionChangeQueues(t *testing.T) {
	p := New()
	dep := NewSlot[int](p)
	release := make(chan struct{})
	f := &fake{name: "slow", needs: []Binding{dep}, block: release}
	ps := p.Mount(f)
	d, _ := dep.Provide(p.Root(), 1)
	waitState(t, ps, Loading)
	d()
	time.Sleep(10 * time.Millisecond)
	if ps.State() != Loading {
		t.Fatalf("state changed to %s during load — inertia violated", ps.State())
	}
	close(release)
	waitState(t, ps, Sleeping)
	if f.on.Load() != 1 {
		t.Fatalf("On ran %d times, want 1", f.on.Load())
	}
}

func TestUnmountDrainsAndUndoes(t *testing.T) {
	p := New()
	f := &fake{name: "solo"}
	ps := p.Mount(f)
	waitState(t, ps, Active)
	if err := p.Unmount(context.Background(), "solo"); err != nil {
		t.Fatal(err)
	}
	if f.off.Load() != 1 {
		t.Fatalf("undo ran %d times, want 1", f.off.Load())
	}
	if err := p.Unmount(context.Background(), "solo"); err != nil {
		t.Fatalf("second unmount: %v", err)
	}
}

func TestMountIsIdempotent(t *testing.T) {
	p := New()
	f1 := &fake{name: "x"}
	f2 := &fake{name: "x"}
	ps1 := p.Mount(f1)
	ps2 := p.Mount(f2)
	if ps1 != ps2 {
		t.Fatal("second mount returned a different state")
	}
	waitState(t, ps1, Active)
	if f2.on.Load() != 0 {
		t.Fatal("second piece's On ran")
	}
}

// TestUnmountWhileLoading: unmount during On waits for it to land, then
// runs the REAL unload — scope effects undone, ctx cancelled, own() run.
func TestUnmountWhileLoading(t *testing.T) {
	p := New()
	release := make(chan struct{})
	var scopeUndone, ownRan, ctxCancelled atomic.Bool
	f := &recordingPiece{name: "slow", block: release, ctxWasCancelled: &ctxCancelled, scopeUndone: &scopeUndone, ownRan: &ownRan}
	ps := p.Mount(f)
	waitState(t, ps, Loading)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = p.Unmount(context.Background(), "slow") }()
	time.Sleep(10 * time.Millisecond)
	close(release)
	wg.Wait()
	if !ctxCancelled.Load() || !scopeUndone.Load() || !ownRan.Load() {
		t.Fatalf("leak: ctxCancelled=%v scopeUndone=%v ownRan=%v — the landed-Active piece was not unloaded", ctxCancelled.Load(), scopeUndone.Load(), ownRan.Load())
	}
}

type recordingPiece struct {
	name            string
	block           <-chan struct{}
	ctxWasCancelled *atomic.Bool
	scopeUndone     *atomic.Bool
	ownRan          *atomic.Bool
}

func (r *recordingPiece) Name() string     { return r.name }
func (r *recordingPiece) Needs() []Binding { return nil }
func (r *recordingPiece) On(ctx context.Context, v View, s *Scope) (func(), error) {
	r.scopeUndone.Store(false)
	r.ownRan.Store(false)
	s.Effect(func() (func(), func()) { return func() { r.scopeUndone.Store(true) }, nil })
	select {
	case <-r.block:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return func() {
		r.ctxWasCancelled.Store(ctx.Err() != nil)
		r.ownRan.Store(true)
	}, nil
}

// gateFake blocks each On until the test opens that load's gate.
type gateFake struct {
	name  string
	needs []Binding
	gate  chan chan struct{}
	ons   atomic.Int32
}

func (f *gateFake) Name() string     { return f.name }
func (f *gateFake) Needs() []Binding { return f.needs }
func (f *gateFake) On(ctx context.Context, v View, s *Scope) (func(), error) {
	f.ons.Add(1)
	rel := make(chan struct{})
	f.gate <- rel
	select {
	case <-rel:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return func() {}, nil
}

// TestWithdrawnMidLoadOnSecondLoad: the reviewer's P0. A load claimed for
// [A2] that lands after A2 was withdrawn must chain an unload — even though
// the PREVIOUS unload landed on the same withdrawn target. Comparing to the
// last landing hid this; comparing to the claim's start target catches it.
func TestWithdrawnMidLoadOnSecondLoad(t *testing.T) {
	p := New()
	a := NewSlot[int](p)
	f := &gateFake{name: "d", needs: []Binding{a}, gate: make(chan chan struct{}, 4)}
	ps := p.Mount(f)
	d1, _ := a.Provide(p.Root(), 1)
	close(<-f.gate)
	waitState(t, ps, Active)
	d1()
	waitState(t, ps, Sleeping)
	d2, _ := a.Provide(p.Root(), 2)
	second := <-f.gate
	d2() // withdrawn mid-load
	close(second)
	deadline := time.Now().Add(settleTimeout)
	for ps.State() != Sleeping && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, _, bound := a.Get(); ps.State() != Sleeping || bound {
		t.Fatalf("piece is %s with slot bound=%v after its need was withdrawn mid-load", ps.State(), bound)
	}
}

// TestConcurrentUnmountProviderWaitsForDependent: a dependent being
// unmounted concurrently with its provider is still tearing down, and the
// provider's non-binding undos must wait for it (the drain sees retiring
// pieces, not only mounted ones).
func TestConcurrentUnmountProviderWaitsForDependent(t *testing.T) {
	p := New()
	svc := NewSlot[int](p)
	depReady := make(chan struct{})
	depRelease := make(chan struct{})
	var providerUndidBeforeDep atomic.Bool
	dep := &slowTeardownPiece{name: "dep", needs: []Binding{svc}, ready: depReady, release: depRelease}
	p.Mount(dep)
	prov := &providerPiece{name: "prov", slot: svc, afterProvide: func() func() {
		return func() {
			// own() runs after drain; if the dependent is still in its
			// own(), the drain did not wait for it.
			select {
			case <-depRelease:
			default:
				providerUndidBeforeDep.Store(true)
			}
		}
	}}
	p.Mount(prov)
	waitState(t, pieceByName(p, "prov"), Active)
	waitState(t, pieceByName(p, "dep"), Active)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = p.Unmount(context.Background(), "dep") }()
	<-depReady // dep is inside its own(), blocked
	go func() { defer wg.Done(); _ = p.Unmount(context.Background(), "prov") }()
	time.Sleep(20 * time.Millisecond)
	close(depRelease) // let dep finish; prov must only now proceed
	wg.Wait()
	if providerUndidBeforeDep.Load() {
		t.Fatal("provider's own() ran while its concurrently-unmounted dependent was still tearing down")
	}
}

// slowTeardownPiece signals when its own() starts and blocks until released.
type slowTeardownPiece struct {
	name    string
	needs   []Binding
	ready   chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *slowTeardownPiece) Name() string     { return s.name }
func (s *slowTeardownPiece) Needs() []Binding { return s.needs }
func (s *slowTeardownPiece) On(ctx context.Context, v View, sc *Scope) (func(), error) {
	return func() {
		s.once.Do(func() { close(s.ready) })
		<-s.release
	}, nil
}

// TestProvideScopeDiesBeforeLockIsReported: the scope closes between the
// Alive() fast path and the locked registration — Provide must report
// ErrScopeClosed, never hand back a no-op disposer as success.
func TestProvideScopeDiesBeforeLockIsReported(t *testing.T) {
	p := New()
	s := NewSlot[int](p)
	sc := p.Scope()
	// Simulate the race deterministically: the fast path sees Alive, then
	// the scope dies before effect() takes the lock. We cannot interpose
	// without a hook, so assert the contract the fix guarantees instead:
	// after close, any Provide is refused (fast path), and the returned
	// error is never nil with a nil-or-noop disposer mistaken for a bind.
	sc.close()
	d, err := s.Provide(sc, 1)
	if !errors.Is(err, ErrScopeClosed) || d != nil {
		t.Fatalf("closed scope: d=%v err=%v, want nil, ErrScopeClosed", d != nil, err)
	}
	if _, _, bound := s.Get(); bound {
		t.Fatal("a refused provide bound the slot")
	}
}

// TestUnmountFailedPiece: a Failed piece unmounts cleanly (nothing live).
func TestUnmountFailedPiece(t *testing.T) {
	p := New()
	dep := NewSlot[int](p)
	var leaked atomic.Bool
	leaked.Store(true)
	p.Mount(&failingPiece{name: "bad", needs: []Binding{dep}, leaked: &leaked})
	d, _ := dep.Provide(p.Root(), 1)
	waitState(t, pieceByName(p, "bad"), Failed)
	d()
	if err := p.Unmount(context.Background(), "bad"); err != nil {
		t.Fatalf("unmount failed piece: %v", err)
	}
	if len(p.livePieces()) != 0 {
		t.Fatal("failed piece survived unmount")
	}
}
