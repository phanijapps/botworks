package eino

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// TestWardGuardsWithoutHost (reviewer P1-1): the exported ward guards are
// called by the composition root on every synthesis/evidence review. With
// no host for the session — no product bound the "wards" slot — they must
// behave like the product host's own nil branch (unhosted data passes,
// hosted data is refused with a typed error), never panic on the nil
// interface. Before the fix these panicked; no test covered them.
func TestWardGuardsWithoutHost(t *testing.T) {
	t.Parallel()
	a := newDelegatingAdapter(t, &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"unused": {{content: "x"}},
	}}}, agentSnap)
	a.mu.Lock()
	hosted := a.wardHosts["never-hosted"]
	a.mu.Unlock()
	if hosted != nil {
		t.Fatalf("fixture: expected no host, got %T", hosted)
	}

	t.Run("unhosted binds", func(t *testing.T) {
		called := false
		if err := a.WithWardSourceIdentity("s", domain.UnhostedWardSourceIdentity(), func() error { called = true; return nil }); err != nil {
			t.Fatalf("unhosted identity must bind without a host: %v", err)
		}
		if !called {
			t.Fatal("bind was not called")
		}
	})
	t.Run("unhosted with a non-zero epoch binds", func(t *testing.T) {
		// A live host stamps its epoch on unhosted identities too (P1-2).
		id := domain.UnhostedWardSourceIdentity()
		id.Epoch = 7
		if err := a.WithWardSourceIdentity("s", id, func() error { return nil }); err != nil {
			t.Fatalf("epoch on an unhosted identity must not matter: %v", err)
		}
	})
	t.Run("unhosted commits", func(t *testing.T) {
		prepared, committed := false, false
		err := a.WithWardSourceCommit("s", domain.UnhostedWardSourceIdentity(),
			func() error { prepared = true; return nil },
			func() error { committed = true; return nil })
		if err != nil || !prepared || !committed {
			t.Fatalf("unhosted commit: err=%v prepared=%v committed=%v", err, prepared, committed)
		}
	})
	t.Run("hosted is refused", func(t *testing.T) {
		hostedID := domain.WardSourceIdentity{Ward: "stock-analysis", Token: strings.Repeat("a", 64), Policy: strings.Repeat("b", 64)}
		called := false
		err := a.WithWardSourceIdentity("s", hostedID, func() error { called = true; return nil })
		if err == nil || !strings.Contains(err.Error(), "identity changed") {
			t.Fatalf("hosted identity without a host must be refused with the typed error, got %v", err)
		}
		if called {
			t.Fatal("bind ran for a hosted identity with no host")
		}
		if err := a.WithWardSourceCommit("s", hostedID, func() error { return nil }, func() error { return nil }); err == nil {
			t.Fatal("hosted commit without a host must be refused")
		}
	})
}

// TestUnhostedHistorySurvivesProviderUnbinding (reviewer P1-2): a source
// fetched OUTSIDE any ward while a host existed is UNHOSTED. If the
// product later runs with no ward provider bound (restart without wards),
// re-authorizing that history must ADMIT it through every nil-host path —
// history policy, goal review, the exported guards.
func TestUnhostedHistorySurvivesProviderUnbinding(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("unhosted source evidence"))
	}))
	t.Cleanup(server.Close)
	sid := "unhosted-then-unbound"
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"first goal":  {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "first answer"}},
		"second goal": {{content: "second answer"}},
	}}}
	a := newDelegatingAdapter(t, gen, agentSnap)
	vault := newWardVault(t)
	a.SetWardProvider(vault)
	// Host exists, a ward was entered and LEFT: the host's epoch is now
	// non-zero, so an unhosted fetch below records unhosted@epoch≠0.
	if err := a.EnsureWard(t.Context(), sid, "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	a.DropWard(sid)
	budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 1}
	first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first goal", Model: "prov/m1", Budget: budget}))
	if !completed(first) {
		t.Fatalf("first run failed: %+v", first)
	}
	// The recorded identity is unhosted. NOTE the epoch: the store does
	// not persist it (native_fetch_ward_v1 has no epoch column), so a
	// RECORDED identity is always epoch 0 — which is why the old
	// whole-struct compare never actually refused this path. The compare
	// is still wrong in principle (a live identity carries the epoch; the
	// store's own classifier and nativeWardIdentity both ignore it), so
	// IsUnhosted is epoch-insensitive — proven directly in
	// TestWardGuardsWithoutHost. This test proves the END-TO-END nil-host
	// admission: history policy, goal review and the guards all run with
	// no host and admit the unhosted history.
	snap, err := a.st.ExactRootSnapshotWithNative(t.Context(), sid, "exec-root-"+sid, 100, 1024*1024)
	if err != nil || len(snap.NativeSources) != 1 {
		t.Fatalf("native sources: %d %v", len(snap.NativeSources), err)
	}
	if id := snap.NativeSources[0].Ward; !id.IsUnhosted() {
		t.Fatalf("fixture: want an unhosted identity, got %+v", id)
	}
	// The product restarts without wards: provider gone, hosts gone.
	a.mu.Lock()
	a.wards = nil
	a.wardHosts = nil
	a.mu.Unlock()
	second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "second goal", Model: "prov/m1", Budget: budget}))
	if !completed(second) {
		for _, ev := range second {
			if strings.Contains(ev.Text, "reauthorized") || strings.Contains(ev.Text, "ward host") {
				t.Fatalf("unhosted history was refused without a host: %s", ev.Text)
			}
		}
		t.Fatalf("follow-up run failed: %+v", second)
	}
}
