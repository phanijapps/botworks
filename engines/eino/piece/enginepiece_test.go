package piece

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
	"zbot/zh/domain"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/compose"
	"zbot/zh/eventbus"
)

// deps builds real dependencies. Nothing here dials a model: constructing
// the adapter and applying its setters never makes a network call, so the
// piece's lifecycle is provable without a provider.
func deps(t *testing.T) Deps {
	t.Helper()
	root := t.TempDir()
	paths := config.NewPaths(root)
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "fake", Type: "openai-compatible", BaseURL: "http://127.0.0.1:1/v1"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	db, err := store.Open(root + "/zbot.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	reg := registry.New()
	return Deps{ProviderStore: ps, Store: db, Bus: eventbus.New(), Tools: builtinStandIn{}, Snapshot: reg.Snapshot}
}

func waitActive(t *testing.T, ps *compose.PieceState) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != compose.Active {
		if ps.State() == compose.Failed {
			t.Fatalf("engine piece failed: %v", ps.Err())
		}
		if time.Now().After(deadline) {
			t.Fatalf("engine piece stuck in %s", ps.State())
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

// TestOnBuildsConfiguresAndPublishes: construction, the configure callback
// and publication happen in that order, exactly once each.
func TestOnBuildsConfiguresAndPublishes(t *testing.T) {
	d := deps(t)
	var order []string
	p := compose.New()
	slot := compose.NewSlot[domain.AgentEngine](p)
	ps := p.Mount(&Engine{Deps: d, Slot: slot, Configure: func(eng *einoengine.Adapter) error {
		order = append(order, "configure")
		if err := eng.SetLoop("adk"); err != nil {
			return err
		}
		return nil
	}})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "engine") })
	waitActive(t, ps)

	eng, _, ok := slot.Get()
	if !ok || eng == nil {
		t.Fatal("engine not published on the slot")
	}
	if len(order) != 1 || order[0] != "configure" {
		t.Fatalf("configure ran %v, want exactly once", order)
	}
	// The published engine is the configured one and is callable: IsLive is
	// the one truth about liveness, false for a session that never ran.
	if eng.IsLive("nobody") {
		t.Fatal("a freshly published engine reports a live session")
	}
}

// TestConfigureFailurePublishesNothing: a Configure error fails the load
// before anything is published; the error is wrapped.
func TestConfigureFailurePublishesNothing(t *testing.T) {
	d := deps(t)
	boom := errors.New("bad loop")
	p := compose.New()
	slot := compose.NewSlot[domain.AgentEngine](p)
	ps := p.Mount(&Engine{Deps: d, Slot: slot, Configure: func(*einoengine.Adapter) error { return boom }})
	waitFailed(t, ps)
	if !errors.Is(ps.Err(), boom) {
		t.Fatalf("err = %v, want the configure error wrapped", ps.Err())
	}
	if _, _, ok := slot.Get(); ok {
		t.Fatal("failed piece left an engine published")
	}
}

// TestOffWithdrawsTheSlot: unmounting removes the binding; consumers that
// still hold the adapter keep a callable object (nothing to close).
func TestOffWithdrawsTheSlot(t *testing.T) {
	d := deps(t)
	p := compose.New()
	slot := compose.NewSlot[domain.AgentEngine](p)
	ps := p.Mount(&Engine{Deps: d, Slot: slot})
	waitActive(t, ps)
	eng, _, _ := slot.Get()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Unmount(ctx, "engine"); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	if _, _, ok := slot.Get(); ok {
		t.Fatal("slot still bound after unmount")
	}
	// The held adapter is still a valid object — Off has nothing to close.
	if eng.IsLive("any") {
		t.Fatal("a retired engine reports a live session")
	}
}

// TestRemountIsClean: a fresh mount builds a fresh engine.
func TestRemountIsClean(t *testing.T) {
	d := deps(t)
	p := compose.New()
	slot := compose.NewSlot[domain.AgentEngine](p)
	ps := p.Mount(&Engine{Deps: d, Slot: slot})
	waitActive(t, ps)
	first, _, _ := slot.Get()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Unmount(ctx, "engine"); err != nil {
		t.Fatalf("unmount: %v", err)
	}
	ps2 := p.Mount(&Engine{Deps: d, Slot: slot})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "engine") })
	waitActive(t, ps2)
	second, _, _ := slot.Get()
	if first == second {
		t.Fatal("remount reused the old adapter")
	}
}

// TestNoSlotFailsBeforeBuilding: misconfiguration is caught before the
// adapter is constructed.
func TestNoSlotFailsBeforeBuilding(t *testing.T) {
	d := deps(t)
	built := false
	p := compose.New()
	ps := p.Mount(&Engine{Deps: d, Configure: func(*einoengine.Adapter) error { built = true; return nil }})
	waitFailed(t, ps)
	if built {
		t.Fatal("configured an engine for a piece with no slot")
	}
}

// builtinStandIn offers the builtins' two names without importing the
// tools shard: the property under test — the piece composes whatever
// provider it is handed — needs only the names, not a real builtin.
type builtinStandIn struct{}

func (builtinStandIn) Tools() []domain.Tool {
	return []domain.Tool{standInTool{"clock.now"}, standInTool{"echo"}}
}

type standInTool struct{ name string }

func (t standInTool) Def() domain.Def                                { return domain.Def{Name: t.name} }
func (t standInTool) Exec(_ context.Context, _ string) domain.Result { return domain.Result{} }

// TestPiecePublishesTheSeam: the slot's type is zh/domain.AgentEngine (a
// compile-time fact about the field), and what lands on it is THIS engine
// carried as the seam — the consumer pieces read a seam value, the
// composition root asserts the concrete type once (18).
func TestPiecePublishesTheSeam(t *testing.T) {
	// compile-time: the field must be assignable to a *compose.Slot[domain.AgentEngine]
	// parameter — the assertion the linter lets stand.
	var wantsSeam = func(*compose.Slot[domain.AgentEngine]) {}
	wantsSeam((&Engine{}).Slot)
	d := deps(t)
	p := compose.New()
	slot := compose.NewSlot[domain.AgentEngine](p)
	ps := p.Mount(&Engine{Deps: d, Slot: slot})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "engine") })
	waitActive(t, ps)
	eng, _, ok := slot.Get()
	if !ok || eng == nil {
		t.Fatal("engine not published on the seam")
	}
	adapter, ok := eng.(*einoengine.Adapter)
	if !ok {
		t.Fatalf("the slot holds %T, want the eino adapter carried as the seam", eng)
	}
	if eng.Name() != "eino" || adapter.Name() != "eino" {
		t.Fatalf("published engine is %q / %q, want eino", eng.Name(), adapter.Name())
	}
}
