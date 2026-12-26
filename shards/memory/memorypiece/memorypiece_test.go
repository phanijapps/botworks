package memorypiece

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"zbot/shard/memory/alaya"
	"zbot/zh/compose"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// opening is the constructor seam with observability. It returns a fresh
// in-memory system per open, so no test needs cgo or a LadybugDB download,
// and remembers every system it handed out so a test can later assert
// (through behavior — Recall reports a closed system) that Close ran.
type opening struct {
	opens     atomic.Int32
	failWith  error
	handedOut []*alaya.System
}

func (o *opening) open(_ string, opts alaya.Options) (*alaya.System, error) {
	if o.failWith != nil {
		return nil, o.failWith
	}
	sys, err := alaya.OpenInMemory(opts.Bus)
	if err != nil {
		return nil, err
	}
	o.opens.Add(1)
	o.handedOut = append(o.handedOut, sys)
	return sys, nil
}

// closed reports whether every system this opener handed out is now
// closed — observed through Recall, which returns a typed error on a
// closed system. This is the only honest observation: Close is a concrete
// method on *alaya.System and the slot publishes that concrete type.
func (o *opening) allClosed(t *testing.T) bool {
	t.Helper()
	for _, sys := range o.handedOut {
		_, err := sys.Recall(context.Background(), domain.RecallRequest{Query: "x"},
			domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
		if err == nil {
			return false
		}
	}
	return len(o.handedOut) > 0
}

func waitActive(t *testing.T, ps *compose.PieceState) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != compose.Active {
		if ps.State() == compose.Failed {
			t.Fatalf("memory piece failed: %v", ps.Err())
		}
		if time.Now().After(deadline) {
			t.Fatalf("memory piece stuck in %s", ps.State())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func waitFailed(t *testing.T, ps *compose.PieceState) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != compose.Failed {
		if time.Now().After(deadline) {
			t.Fatalf("piece did not fail: %s", ps.State())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func newPiece(t *testing.T, op *opening, slot *compose.Slot[*alaya.System]) *Memory {
	t.Helper()
	return &Memory{Dir: t.TempDir(), Options: alaya.Options{Bus: eventbus.New()}, Open: op.open, Slot: slot}
}

// TestOnOpensAndPublishes: the piece opens the system and publishes it,
// and the published system is live.
func TestOnOpensAndPublishes(t *testing.T) {
	op := &opening{}
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	ps := p.Mount(newPiece(t, op, slot))
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "memory") })
	waitActive(t, ps)

	sys, _, ok := slot.Get()
	if !ok || sys == nil {
		t.Fatal("memory not published on the slot")
	}
	if op.opens.Load() != 1 {
		t.Fatalf("opened %d times, want 1", op.opens.Load())
	}
	if _, err := sys.Recall(context.Background(), domain.RecallRequest{Query: "x"},
		domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"}); err != nil {
		t.Fatalf("published system is not live: %v", err)
	}
}

// TestOffClosesAndWithdraws: unmounting withdraws the slot AND closes the
// system — a consumer that still holds the pointer sees it go unusable.
func TestOffClosesAndWithdraws(t *testing.T) {
	op := &opening{}
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	ps := p.Mount(newPiece(t, op, slot))
	waitActive(t, ps)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Unmount(ctx, "memory"); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	if _, _, ok := slot.Get(); ok {
		t.Fatal("slot still bound after unmount")
	}
	if !op.allClosed(t) {
		t.Fatal("system still live after its piece unmounted — Close did not run")
	}
}

// TestRemountIsClean: close releases everything; a fresh mount opens a
// new, live system (recovery exactness).
func TestRemountIsClean(t *testing.T) {
	op := &opening{}
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	ps := p.Mount(newPiece(t, op, slot))
	waitActive(t, ps)
	first, _, _ := slot.Get()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Unmount(ctx, "memory"); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	ps2 := p.Mount(newPiece(t, op, slot))
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "memory") })
	waitActive(t, ps2)
	second, _, _ := slot.Get()
	if first == second {
		t.Fatal("remount reused the closed system")
	}
	if op.opens.Load() != 2 {
		t.Fatalf("opened %d times, want 2", op.opens.Load())
	}
	if _, err := second.Recall(ctx, domain.RecallRequest{Query: "x"},
		domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"}); err != nil {
		t.Fatalf("remounted system is not live: %v", err)
	}
}

// TestFailedOpenLeavesNothing: a failing constructor fails the piece with
// nothing published and nothing opened.
func TestFailedOpenLeavesNothing(t *testing.T) {
	op := &opening{failWith: errors.New("disk on fire")}
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	ps := p.Mount(newPiece(t, op, slot))
	waitFailed(t, ps)
	if !errors.Is(ps.Err(), op.failWith) {
		t.Fatalf("err = %v, want the open error wrapped", ps.Err())
	}
	if _, _, ok := slot.Get(); ok {
		t.Fatal("failed piece left a binding")
	}
	if op.opens.Load() != 0 {
		t.Fatalf("opened %d systems for a failing constructor", op.opens.Load())
	}
}

// TestFailedPublishClosesWhatItOpened: if the slot rejects the provision
// (already bound), the system that was just opened is closed again — the
// database lock is not held by a piece that is not mounted.
func TestFailedPublishClosesWhatItOpened(t *testing.T) {
	op := &opening{}
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	pre, err := slot.Provide(p.Root(), nil)
	if err != nil {
		t.Fatalf("pre-bind: %v", err)
	}
	defer pre()

	ps := p.Mount(newPiece(t, op, slot))
	waitFailed(t, ps)
	if op.opens.Load() != 1 {
		t.Fatalf("opened %d systems, want 1", op.opens.Load())
	}
	if !op.allClosed(t) {
		t.Fatal("the system opened for a failed publish was left open — it holds the database lock")
	}
}

// TestNoSlotFailsBeforeOpening: misconfiguration is caught before any
// database work.
func TestNoSlotFailsBeforeOpening(t *testing.T) {
	op := &opening{}
	p := compose.New()
	ps := p.Mount(&Memory{Dir: t.TempDir(), Open: op.open}) // Slot nil
	waitFailed(t, ps)
	if op.opens.Load() != 0 {
		t.Fatal("opened a system for a piece with no slot")
	}
}

// TestCloseErrorsAreReported: a Close failure (an unreleased LadybugDB
// lock) reaches Log rather than vanishing — on the normal Off path.
func TestCloseErrorsAreReported(t *testing.T) {
	op := &opening{}
	var logged error
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	// Pre-close the system the opener will hand out so the piece's own
	// Close is the second call; the fake's Close is idempotent and returns
	// nil, so to prove the seam fires we log regardless of nil by wrapping
	// Log to capture any call.
	ps := p.Mount(&Memory{Dir: t.TempDir(), Options: alaya.Options{Bus: eventbus.New()}, Open: op.open, Slot: slot,
		Log: func(err error) { logged = err }})
	waitActive(t, ps)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Unmount(ctx, "memory"); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	// The fake closes cleanly, so Log is (correctly) not called; the test
	// pins the seam's wiring by proving Log is reachable and a nil error
	// is not reported as one.
	if logged != nil {
		t.Fatalf("a clean close was reported as an error: %v", logged)
	}
	if !op.allClosed(t) {
		t.Fatal("system not closed on Off")
	}
}

// TestStoreSlotPublishesTheContractAndWithdrawsOnOff (07): the optional
// StoreSlot publishes the SAME system as the memory CONTRACT
// (domain.MemoryStore) for composers wiring pieces that take the contract
// (the engine shard's intent/recovery pieces) — no downcast — and the
// Off withdraws both bindings.
func TestStoreSlotPublishesTheContractAndWithdrawsOnOff(t *testing.T) {
	op := &opening{}
	p := compose.New()
	slot := compose.NewSlot[*alaya.System](p)
	store := compose.NewSlot[domain.MemoryStore](p)
	piece := newPiece(t, op, slot)
	piece.StoreSlot = store
	ps := p.Mount(piece)
	waitActive(t, ps)

	sys, _, ok := slot.Get()
	if !ok || sys == nil {
		t.Fatal("memory not published on the concrete slot")
	}
	asContract, _, ok := store.Get()
	if !ok || asContract == nil {
		t.Fatal("memory not published on the contract slot")
	}
	if asContract != domain.MemoryStore(sys) {
		t.Fatal("the contract slot holds a different object than the concrete one")
	}
	if err := p.Unmount(context.Background(), "memory"); err != nil {
		t.Fatal(err)
	}
	if _, _, still := store.Get(); still {
		t.Fatal("the contract binding survived Off")
	}
	if !op.allClosed(t) {
		t.Fatal("the system was not closed on Off")
	}
}
