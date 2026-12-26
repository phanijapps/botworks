package recoverypiece

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"zbot/zh/domain"

	"zbot/shard/engine/memtest"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/shard/engine/synthesis"
	"zbot/zh/compose"
	"zbot/zh/eventbus"
)

func waitState(t *testing.T, ps *compose.PieceState, want compose.State) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != want {
		if time.Now().After(deadline) {
			t.Fatalf("recovery piece: state %s, want %s (err %v)", ps.State(), want, ps.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

type world struct {
	t     *testing.T
	p     *compose.Plate
	slots Slots
	out   *compose.Slot[*synthesis.Service]
	ps    *compose.PieceState

	configures atomic.Int32
	failWith   error
	svc        *synthesis.Service
	logged     atomic.Int32
}

func newWorld(t *testing.T) *world {
	t.Helper()
	p := compose.New()
	w := &world{t: t, p: p}
	w.slots = Slots{
		Engine:   compose.NewSlot[domain.AgentEngine](p),
		Memory:   compose.NewSlot[domain.MemoryStore](p),
		Registry: compose.NewSlot[*registry.Registry](p),
	}
	w.out = compose.NewSlot[*synthesis.Service](p)
	w.ps = p.Mount(&Piece[struct{}]{
		Slots: w.slots,
		Slot:  w.out,
		Log:   func(error) { w.logged.Add(1) },
		Configure: func(live Live, _ Deps[struct{}]) (*synthesis.Service, error) {
			w.configures.Add(1)
			if w.failWith != nil {
				return nil, w.failWith
			}
			// A real service; nothing dials a model. Closing() is the
			// observable that proves Shutdown ran.
			db, err := store.Open(t.TempDir() + "/db")
			if err != nil {
				return nil, err
			}
			t.Cleanup(func() { _ = db.Close() })
			w.svc = &synthesis.Service{Store: db, Bus: eventbus.New()}
			return w.svc, nil
		},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = p.Unmount(ctx, "recovery")
	})
	return w
}

// provideEach binds the three slots with real values and returns the disposers.
func (w *world) provideEach() (d struct{ Engine, Memory, Registry func() }) {
	reg := registry.New()
	mem, _ := memtest.New()
	eng := fakeEngine{}
	d.Engine, _ = w.slots.Engine.Provide(w.p.Root(), eng)
	d.Memory, _ = w.slots.Memory.Provide(w.p.Root(), mem)
	d.Registry, _ = w.slots.Registry.Provide(w.p.Root(), reg)
	w.t.Cleanup(func() { _ = mem.Close() })
	return d
}

func TestSleepsUntilEveryNeedIsLive(t *testing.T) {
	w := newWorld(t)
	reg := registry.New()
	d1, _ := w.slots.Engine.Provide(w.p.Root(), fakeEngine{})
	time.Sleep(20 * time.Millisecond)
	if w.configures.Load() != 0 {
		t.Fatal("Configure ran before every need was live")
	}
	mem, _ := memtest.New()
	d2, _ := w.slots.Memory.Provide(w.p.Root(), mem)
	time.Sleep(20 * time.Millisecond)
	if w.configures.Load() != 0 {
		t.Fatal("Configure ran with the registry still missing")
	}
	d3, _ := w.slots.Registry.Provide(w.p.Root(), reg)
	waitState(t, w.ps, compose.Active)
	if w.configures.Load() != 1 {
		t.Fatalf("Configure ran %d times, want 1", w.configures.Load())
	}
	if got, _, ok := w.out.Get(); !ok || got != w.svc {
		t.Fatal("service not published on the slot")
	}
	d1()
	d2()
	d3()
}

// TestOffRunsShutdown: the piece's undo IS the service's Shutdown — after
// unmount the service refuses to start a recovery. This is the guarantee
// that separates this piece from the ones before it: it owns goroutines.
func TestOffRunsShutdown(t *testing.T) {
	w := newWorld(t)
	ds := w.provideEach()
	waitState(t, w.ps, compose.Active)
	svc := w.svc

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := w.p.Unmount(ctx, "recovery"); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	if _, _, ok := w.out.Get(); ok {
		t.Fatal("slot still bound after unmount")
	}
	// Shutdown ran: the service reports closing. This is the guarantee
	// that separates this piece from the ones before it — it owns
	// goroutines, and Off drains them.
	if !svc.Closing() {
		t.Fatal("after unmount the service is not closing — Shutdown did not run")
	}
	_ = ds
}

func TestFailedConfigureLeavesNothing(t *testing.T) {
	w := newWorld(t)
	w.failWith = errors.New("recipe refused")
	ds := w.provideEach()
	defer func() { ds.Engine(); ds.Memory(); ds.Registry() }()
	waitState(t, w.ps, compose.Failed)
	if !errors.Is(w.ps.Err(), w.failWith) {
		t.Fatalf("err = %v", w.ps.Err())
	}
	if _, _, ok := w.out.Get(); ok {
		t.Fatal("a failed Configure published a service")
	}
}

func TestReformsWhenAProviderIsReplaced(t *testing.T) {
	w := newWorld(t)
	ds := w.provideEach()
	waitState(t, w.ps, compose.Active)
	first := w.svc

	ds.Registry()
	waitState(t, w.ps, compose.Sleeping)
	d, err := w.slots.Registry.Provide(w.p.Root(), registry.New())
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, w.ps, compose.Active)
	if w.configures.Load() != 2 {
		t.Fatalf("Configure ran %d times, want 2 (re-formed)", w.configures.Load())
	}
	if w.svc == first {
		t.Fatal("re-formed piece reused the shut-down service")
	}
	d()
}

// shard (rule 6.2).

// fakeEngine is the seam and nothing else: six methods, no behaviour. The
// consumer pieces must not need more than zh/domain.AgentEngine — if they
// did, this would not compile.
type fakeEngine struct{}

func (fakeEngine) Name() string { return "fake" }
func (fakeEngine) RunGoal(context.Context, domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	return nil, nil
}
func (fakeEngine) Resume(context.Context, string, domain.UserInput) (<-chan domain.TimelineEvent, error) {
	return nil, nil
}
func (fakeEngine) Cancel(context.Context, string) error               { return nil }
func (fakeEngine) IsLive(string) bool                                 { return false }
func (fakeEngine) Steer(context.Context, string, string) (int, error) { return 0, nil }

// TestEngineSlotIsTheSeam: three proofs that this piece knows the seam and
// no engine (18). Compile-time — the slot field's type is
// zh/domain.AgentEngine. Source-level — no file in the package names an
// engine by its import path). Behaviour — the value read through the slot is
// the seam value that was provided.
func TestEngineSlotIsTheSeam(t *testing.T) {
	// compile-time: the field must be assignable to a *compose.Slot[domain.AgentEngine]
	// parameter — the assertion the linter lets stand.
	var wantsSeam = func(*compose.Slot[domain.AgentEngine]) {}
	wantsSeam((&Slots{}).Engine)
	const engineImportPrefix = "zbot/" + "engine/"
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("listing the package's sources: %v (%d files)", err, len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// Built at run time so this test's own source never matches itself.
		if bytes.Contains(b, []byte(`"`+engineImportPrefix)) {
			t.Errorf("%s names an engine; this piece knows only zh/domain.AgentEngine", f)
		}
	}
	w := newWorld(t)
	d := w.provideEach()
	t.Cleanup(func() { d.Registry(); d.Memory(); d.Engine() })
	waitState(t, w.ps, compose.Active)
	eng, _, ok := w.slots.Engine.Get()
	if !ok || eng != domain.AgentEngine(fakeEngine{}) {
		t.Fatalf("the slot holds %T, want the seam value provided", eng)
	}
}
