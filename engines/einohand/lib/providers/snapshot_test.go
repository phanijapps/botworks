package providers

import (
	"os"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
)

// snapshotStore builds a store with two configured providers — one bound
// to a fake catalog vendor by its exact endpoint, one local and unbound
// — and makes a small snapshot active.
func snapshotStore(t *testing.T) (*Store, *Catalog) {
	t.Helper()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	yes := true
	doc := &modelsdev.Document{Vendors: map[string]*modelsdev.Vendor{
		"zai-coding-plan": {ID: "zai-coding-plan", API: "https://api.z.ai/api/coding/paas/v4", Models: map[string]*modelsdev.Model{
			"glm-5.3": {ID: "glm-5.3", Limit: modelsdev.Limit{Context: 1000000, Output: 131072}, ToolCall: &yes, Reasoning: &yes, ReasoningOptions: []modelsdev.Option{{Type: "effort", Values: []string{"low", "high", "max"}}}},
		}},
	}}
	// Install the fake as the pin, before anything asks Metadata().
	ix := modelsdev.NewIndex(doc, modelsdev.Meta{Source: "test"})
	store.metaOnce.Do(func() {
		store.bundled = ix
		store.snapshot.Store(ix)
	})
	catalog := NewCatalog()
	catalog.SetEnrich(store.Enrich())
	return store, catalog
}

// The snapshot's facts ride the model on every read path; nothing the
// provider reported is touched; no routing input is stamped.
func TestEnrichmentCarriesFactsAndStampsNoFingerprint(t *testing.T) {
	_, catalog := snapshotStore(t)
	reportedFP := Fingerprint(Provider{Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"})
	catalog.LoadEntry("zai", []Model{{ID: "glm-5.3"}, {ID: "unknown-model"}}, time.Now())
	catalog.LoadEntry("ollama", []Model{{ID: "glm-5.3:cloud", ContextWindow: 1048576, ToolsKnown: true, SupportsTools: true, Tier: "cloud", ProviderFingerprint: reportedFP}}, time.Now())

	// A bound match: the vendor's whole entry, and nothing else.
	m, ok := catalog.Lookup("zai", "glm-5.3")
	if !ok {
		t.Fatal("zai/glm-5.3 not catalogued")
	}
	if m.CatalogScope != modelsdev.ScopeBound || m.CatalogContext != 1000000 || m.CatalogOutput != 131072 || m.CatalogContextMin != 0 {
		t.Fatalf("bound facts = %+v", m)
	}
	if m.CatalogTools == nil || !*m.CatalogTools || m.CatalogReasoning == nil || !*m.CatalogReasoning || len(m.CatalogEffortLevels) != 3 || m.CatalogEffortLevels[0] != "low" {
		t.Fatalf("bound capabilities = %+v", m)
	}
	if m.ContextWindow != 0 || m.ToolsKnown || m.SupportsTools || m.Tier != "" || m.ProviderFingerprint != "" {
		t.Fatalf("enrichment wrote a provider-reported or routing field: %+v", m)
	}

	// A model the snapshot does not know carries nothing.
	if u, _ := catalog.Lookup("zai", "unknown-model"); u.CatalogScope != "" || u.CatalogTools != nil {
		t.Fatalf("unknown model = %+v", u)
	}

	// An Ollama-reported model on an unbound provider: its own report
	// stays first, the cross facts ride beside it, no fingerprint changes.
	o, _ := catalog.Lookup("ollama", "glm-5.3:cloud")
	if o.ContextWindow != 1048576 || !o.ToolsKnown || !o.SupportsTools || o.Tier != "cloud" || o.ProviderFingerprint != reportedFP {
		t.Fatalf("the provider's report was altered: %+v", o)
	}
	if o.CatalogScope != modelsdev.ScopeCross || o.CatalogContextMin != 1000000 || o.CatalogOutput != 131072 || o.CatalogTools != nil || o.CatalogReasoning != nil || o.CatalogContext != 0 {
		t.Fatalf("cross facts = %+v", o)
	}

	// Every read path agrees.
	snap := catalog.Snapshot()
	var flat *CatalogModel
	for i := range snap.Models {
		if snap.Models[i].Provider == "zai" && snap.Models[i].ID == "glm-5.3" {
			flat = &snap.Models[i]
		}
	}
	if flat == nil || flat.CatalogScope != modelsdev.ScopeBound || flat.CatalogContext != 1000000 || flat.CatalogTools == nil || len(flat.CatalogEffortLevels) != 3 || flat.ProviderFingerprint != "" {
		t.Fatalf("Snapshot() entry = %+v", flat)
	}
	if err := catalog.WithSnapshot(func(s CatalogSnapshot) error {
		for _, e := range s.Models {
			if e.Provider == "zai" && e.ID == "glm-5.3" && e.CatalogScope != modelsdev.ScopeBound {
				t.Fatalf("WithSnapshot entry not enriched: %+v", e)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if mor := catalog.ModelOrID("zai", "glm-5.3"); mor.CatalogScope != modelsdev.ScopeBound {
		t.Fatalf("ModelOrID not enriched: %+v", mor)
	}
	// A model named before its provider was ever refreshed reaches the
	// snapshot's facts too: the bare id is qualified through the binding.
	// (ollama lists glm-5.3:cloud, not glm-5.3 — this one is uncatalogued.)
	if mor := catalog.ModelOrID("ollama", "glm-5.3"); mor.ID != "glm-5.3" || mor.CatalogScope != modelsdev.ScopeCross || mor.CatalogContextMin != 1000000 || mor.ContextWindow != 0 {
		t.Fatalf("an uncatalogued model must still reach the catalog facts: %+v", mor)
	}
	if mor := catalog.ModelOrID("zai", "glm-5.3"); mor.CatalogScope != modelsdev.ScopeBound || mor.CatalogContext != 1000000 {
		t.Fatalf("a catalogued model keeps its facts through ModelOrID: %+v", mor)
	}

	// Get stays raw — it is the refresh/persistence view.
	raw, _, ok := catalog.Get("zai")
	if !ok || len(raw) != 2 || raw[0].CatalogScope != "" {
		t.Fatalf("Get() must stay raw: %+v", raw)
	}

	// OnSet persists what discovery wrote, never derived facts.
	var persisted []Model
	catalog.OnSet(func(_ string, models []Model, _ time.Time) { persisted = models })
	catalog.Set("zai", []Model{{ID: "glm-5.3"}})
	if len(persisted) != 1 || persisted[0].CatalogScope != "" {
		t.Fatalf("OnSet received enriched entries: %+v", persisted)
	}
	if p, _ := catalog.Lookup("zai", "glm-5.3"); p.CatalogScope != modelsdev.ScopeBound {
		t.Fatalf("after Set the read is enriched again: %+v", p)
	}
}

// Without a hook the catalog behaves exactly as before; with no snapshot
// the hook is a no-op.
func TestEnrichmentIsOptional(t *testing.T) {
	c := NewCatalog()
	c.LoadEntry("zai", []Model{{ID: "glm-5.3", ContextWindow: 7}}, time.Now())
	if m, _ := c.Lookup("zai", "glm-5.3"); m.CatalogScope != "" || m.ContextWindow != 7 {
		t.Fatalf("no hook, no change: %+v", m)
	}
	c.SetEnrich(func(_ string, m Model) Model { m.CatalogScope = "x"; return m })
	if m, _ := c.Lookup("zai", "glm-5.3"); m.CatalogScope != "x" || m.ContextWindow != 7 {
		t.Fatalf("hook not applied: %+v", m)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(paths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if got := store.Enrich()("nope", Model{ID: "x"}); got.CatalogScope != "" {
		t.Fatalf("an unknown provider enriches nothing: %+v", got)
	}
	if r := applySnapshot(Model{ID: "x"}, modelsdev.Result{Scope: modelsdev.ScopeUnknown}); r.CatalogScope != "" || r.ContextWindow != 0 {
		t.Fatalf("unknown result wrote something: %+v", r)
	}
}
