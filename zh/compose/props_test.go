package compose

import (
	"context"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The guarantee tests: each is a requirement from the spec made into a
// property that runs under -race.

// TestRecoveryExactness: unloading one piece leaves every other piece's
// state exactly as if the unloaded one had never been mounted.
func TestRecoveryExactness(t *testing.T) {
	newWorld := func() (*Plate, *Slot[int]) {
		p := New()
		svc := NewSlot[int](p)
		p.Mount(&fake{name: "consumer", needs: []Binding{svc}})
		p.Mount(&fake{name: "bystander"})
		return p, svc
	}
	pA, svcA := newWorld()
	pA.Mount(&providerPiece{name: "provider", slot: svcA, afterProvide: func() func() { return func() {} }})
	waitState(t, pieceByName(pA, "consumer"), Active)
	if err := pA.Unmount(context.Background(), "provider"); err != nil {
		t.Fatal(err)
	}
	waitState(t, pieceByName(pA, "consumer"), Sleeping)
	pB, svcB := newWorld()
	idleCtx, idleCancel := context.WithTimeout(context.Background(), settleTimeout)
	defer idleCancel()
	for _, ps := range pA.livePieces() {
		_ = ps.WaitIdle(idleCtx)
	}
	for _, ps := range pB.livePieces() {
		_ = ps.WaitIdle(idleCtx)
	}
	if _, _, ok := svcA.Get(); ok {
		t.Fatal("slot still bound after provider unmount")
	}
	if _, _, ok := svcB.Get(); ok {
		t.Fatal("slot bound in a world with no provider")
	}
	for _, n := range []string{"consumer", "bystander"} {
		if pieceByName(pA, n).State() != pieceByName(pB, n).State() {
			t.Fatalf("%s: state after unmount is %s, but %s in a world that never had the provider", n, pieceByName(pA, n).State(), pieceByName(pB, n).State())
		}
	}
	d, err := svcA.Provide(pA.Root(), 99)
	if err != nil {
		t.Fatalf("fresh provide after recovery: %v", err)
	}
	defer d()
	waitState(t, pieceByName(pA, "consumer"), Active)
}

// TestCommittedViewValueStableDuringTeardown: the committed view carries
// the frozen VALUE, readable through teardown even after the provider
// was replaced mid-flight.
func TestCommittedViewValueStableDuringTeardown(t *testing.T) {
	p := New()
	svc := NewSlot[int](p)
	var sawValue atomic.Int64
	teardownStarted := make(chan struct{})
	release := make(chan struct{})
	c := &committedConsumer{slot: svc, teardownStarted: teardownStarted, release: release, saw: &sawValue}
	p.Mount(c)
	d1, _ := svc.Provide(p.Root(), 1)
	waitState(t, pieceByName(p, "committed"), Active)
	go func() { d1() }()
	<-teardownStarted
	d2, err := svc.Provide(p.Root(), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer d2()
	c.release <- struct{}{}
	// Inertia: the unload lands, sees the new provider, chains a reload.
	waitState(t, pieceByName(p, "committed"), Active)
	if got := sawValue.Load(); got != 1 {
		t.Fatalf("teardown read value %d through the committed view; a committed view is frozen at activation and must report the activated-against value (1)", got)
	}
}

type committedConsumer struct {
	slot            *Slot[int]
	teardownStarted chan struct{}
	release         chan struct{}
	saw             *atomic.Int64
	first           sync.Once
}

func (c *committedConsumer) Name() string     { return "committed" }
func (c *committedConsumer) Needs() []Binding { return []Binding{c.slot} }
func (c *committedConsumer) On(ctx context.Context, v View, s *Scope) (func(), error) {
	return func() {
		c.first.Do(func() {
			close(c.teardownStarted)
			<-c.release
			if val, _, ok := Value(v, c.slot); ok {
				c.saw.Store(int64(val))
			} else {
				c.saw.Store(-1)
			}
		})
	}, nil
}

// TestQuiescence: fuzzed mount/unmount/provide/withdraw sequences over an
// acyclic graph always settle — no piece stuck mid-transition. This is
// the test that caught the ambient-scope attribution deadlock in the
// old plate; it earns its keep on every run.
func TestQuiescence(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for round := 0; round < 40; round++ {
		p := New()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		a := NewSlot[int](p)
		b := NewSlot[int](p)
		p.Mount(&fake{name: "consumerA", needs: []Binding{a}})
		p.Mount(&fake{name: "consumerAB", needs: []Binding{a, b}})
		var disposers []Disposer
		for step := 0; step < 30; step++ {
			switch rng.Intn(4) {
			case 0, 1:
				slot := a
				if rng.Intn(2) == 1 {
					slot = b
				}
				if d, err := slot.Provide(p.Root(), rng.Int()); err == nil {
					disposers = append(disposers, d)
				}
			case 2:
				if n := len(disposers); n > 0 {
					i := rng.Intn(n)
					disposers[i]()
					disposers = append(disposers[:i], disposers[i+1:]...)
				}
			case 3:
				p.Mount(&providerPiece{name: pick(rng, []string{"pa", "pb"}), slot: pick(rng, []*Slot[int]{a, b}), afterProvide: func() func() { return func() {} }})
			}
		}
		for _, d := range disposers {
			d()
		}
		for _, ps := range p.livePieces() {
			if err := ps.WaitIdle(ctx); err != nil {
				t.Fatalf("round %d: piece %s stuck in %s: %v", round, ps.spec.Name(), ps.State(), err)
			}
		}
		cancel()
	}
}

func pick[T any](rng *rand.Rand, xs []T) T { return xs[rng.Intn(len(xs))] }
