package eino

import (
	"context"
	"path/filepath"
	"testing"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// TestEngineComposesAnEmptyProvider (05 AC4, the tools half of "any
// combination"): the engine takes its tool plane as a VALUE (New's
// provider parameter / the piece's Deps.Tools) rather than a slot need —
// the donor's recorded design (piece/AGENTS.md, "Why a Configure
// callback"). That is only sound if an EMPTY provider is a valid plane: a
// goal run must complete and no tool may be offered or called. Spec delta
// amended 2026-12-05 (reviewer P1-5) on the strength of this test.
func TestEngineComposesAnEmptyProvider(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "bare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"bare goal": {{content: "no tools needed"}},
	}}}
	a := New(fakeProviderStore{}, db, eventbus.New(), emptyProvider{}, agentSnap)
	// the two admission leases the daemon always wires (newDelegatingAdapter's setup)
	a.SetResolvedCloudModel(func(providers.Provider, string) bool { return true })
	installTestRestrictedAdmission(a)
	installTestSourceAdmissions(a, agentSnap)
	a.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return gen, nil }
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "bare", Goal: "bare goal", Model: "prov/m1"}))
	if !completed(events) {
		t.Fatalf("a run with an empty tool plane must complete: %+v", events)
	}
	for _, ev := range events {
		if ev.ToolCall != nil {
			t.Fatalf("no tool may be offered or called with an empty provider: %+v", ev.ToolCall)
		}
	}
}

// emptyProvider is a bound tools plane with nothing in it — a product
// that mounted the tools shard with no builtins configured.
type emptyProvider struct{}

func (emptyProvider) Tools() []domain.Tool { return nil }
