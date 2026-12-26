package intentpiece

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

	"zbot/shard/engine/intent"
	"zbot/shard/engine/memtest"
	"zbot/shard/engine/registry"
	"zbot/zh/compose"
)

func waitState(t *testing.T, ps *compose.PieceState, want compose.State) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != want {
		if time.Now().After(deadline) {
			t.Fatalf("intent piece: state %s, want %s (err %v)", ps.State(), want, ps.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// world is a plate with the three provider slots and the intent piece.
type world struct {
	t     *testing.T
	p     *compose.Plate
	slots Slots
	out   *compose.Slot[*intent.Wrapper]
	ps    *compose.PieceState

	configures atomic.Int32
	undos      atomic.Int32
	failWith   error
	seen       chan Live
}

func newWorld(t *testing.T) *world {
	t.Helper()
	p := compose.New()
	w := &world{t: t, p: p, seen: make(chan Live, 4)}
	w.slots = Slots{
		Registry: compose.NewSlot[*registry.Registry](p),
		Memory:   compose.NewSlot[domain.MemoryStore](p),
		Engine:   compose.NewSlot[domain.AgentEngine](p),
	}
	w.out = compose.NewSlot[*intent.Wrapper](p)
	w.ps = p.Mount(&Piece[struct{}]{
		Slots: w.slots,
		Slot:  w.out,
		Configure: func(live Live, _ Deps[struct{}]) (*intent.Wrapper, func(), error) {
			w.configures.Add(1)
			if w.failWith != nil {
				return nil, nil, w.failWith
			}
			w.seen <- live
			return &intent.Wrapper{Engine: live.Engine}, func() { w.undos.Add(1) }, nil
		},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = p.Unmount(ctx, "intent")
	})
	return w
}

func TestSleepsUntilEveryNeedIsLive(t *testing.T) {
	w := newWorld(t)
	reg := registry.New()
	d1, _ := w.slots.Registry.Provide(w.p.Root(), reg)
	time.Sleep(20 * time.Millisecond)
	if w.configures.Load() != 0 {
		t.Fatal("Configure ran before every need was live")
	}
	if st := w.ps.State(); st != compose.Sleeping {
		t.Fatalf("state %s with two needs missing, want sleeping", st)
	}
	mem, _ := memtest.New()
	d2, _ := w.slots.Memory.Provide(w.p.Root(), mem)
	time.Sleep(20 * time.Millisecond)
	if w.configures.Load() != 0 {
		t.Fatal("Configure ran with the engine still missing")
	}
	eng := fakeEngine{}
	d3, _ := w.slots.Engine.Provide(w.p.Root(), eng)

	waitState(t, w.ps, compose.Active)
	if w.configures.Load() != 1 {
		t.Fatalf("Configure ran %d times, want 1", w.configures.Load())
	}
	live := <-w.seen
	if live.Registry != reg || live.Memory != mem || live.Engine != eng {
		t.Fatal("Configure did not receive the live providers through the view")
	}
	if got, _, ok := w.out.Get(); !ok || got.Engine != eng {
		t.Fatal("wrapper not published, or not bound to the live engine")
	}
	d1()
	d2()
	d3()
}

func TestReformsWhenAProviderIsReplaced(t *testing.T) {
	w := newWorld(t)
	ds := w.provideEach()
	waitState(t, w.ps, compose.Active)
	<-w.seen // the first activation

	// Withdraw the registry: the wrapper loses a need, unloads (its undo
	// runs), and the output slot goes empty.
	ds.Registry()
	waitState(t, w.ps, compose.Sleeping)
	if w.undos.Load() != 1 {
		t.Fatalf("undo ran %d times after a need was withdrawn, want 1", w.undos.Load())
	}
	if _, _, ok := w.out.Get(); ok {
		t.Fatal("output slot still bound after a need was withdrawn")
	}

	// A NEW registry provider: the wrapper re-forms against it.
	reg2 := registry.New()
	d, err := w.slots.Registry.Provide(w.p.Root(), reg2)
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, w.ps, compose.Active)
	if w.configures.Load() != 2 {
		t.Fatalf("Configure ran %d times, want 2 (re-formed)", w.configures.Load())
	}
	if live := <-w.seen; live.Registry != reg2 {
		t.Fatal("re-formed wrapper did not bind the replacement provider")
	}
	d()
}

// provideEach binds the three slots and returns their disposers by name.
func (w *world) provideEach() (d struct{ Registry, Memory, Engine func() }) {
	reg := registry.New()
	mem, _ := memtest.New()
	eng := fakeEngine{}
	d.Registry, _ = w.slots.Registry.Provide(w.p.Root(), reg)
	d.Memory, _ = w.slots.Memory.Provide(w.p.Root(), mem)
	d.Engine, _ = w.slots.Engine.Provide(w.p.Root(), eng)
	w.t.Cleanup(func() { _ = mem.Close() })
	return d
}

func TestFailedConfigureLeavesNothing(t *testing.T) {
	w := newWorld(t)
	w.failWith = errors.New("recipe refused")
	ds := w.provideEach()
	defer func() { ds.Registry(); ds.Memory(); ds.Engine() }()
	waitState(t, w.ps, compose.Failed)
	if !errors.Is(w.ps.Err(), w.failWith) {
		t.Fatalf("err = %v", w.ps.Err())
	}
	if _, _, ok := w.out.Get(); ok {
		t.Fatal("a failed Configure published a wrapper")
	}
}

func TestUnmountRunsTheRecipesUndo(t *testing.T) {
	w := newWorld(t)
	_ = w.provideEach()
	waitState(t, w.ps, compose.Active)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := w.p.Unmount(ctx, "intent"); err != nil {
		t.Fatal(err)
	}
	if w.undos.Load() != 1 {
		t.Fatalf("recipe undo ran %d times on unmount, want 1", w.undos.Load())
	}
	if _, _, ok := w.out.Get(); ok {
		t.Fatal("output slot still bound after unmount")
	}
}

// shard (rule 6.2): the piece under test composes whatever it is handed.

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
	live := <-w.seen
	if live.Engine != domain.AgentEngine(fakeEngine{}) {
		t.Fatalf("the view yielded %T, want the seam value provided", live.Engine)
	}
	eng, _, ok := w.slots.Engine.Get()
	if !ok || eng != domain.AgentEngine(fakeEngine{}) {
		t.Fatalf("the slot holds %T, want the seam value provided", eng)
	}
}
