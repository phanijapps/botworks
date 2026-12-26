package providers

import (
	"os"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
)

func pinStore(t *testing.T, providersList []config.ProviderConfig) *Store {
	t.Helper()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(paths, config.Config{Providers: providersList}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

var operatorProviders = []config.ProviderConfig{
	{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"},
	{Name: "openrouter", Type: "openai-compatible", BaseURL: "https://openrouter.ai/api/v1"},
	{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
}

// The one chain, end to end through the catalog and the real pin, in
// the operator's own shape: file → ollama → catalog → table →
// catalog-min → fallback.
func TestResolveChainOrder(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteLimitsFile(paths.ProvidersDir, map[string]LimitEntry{"qwen3:32b": {Window: 40960, Reserve: 8192}}); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(paths, config.Config{Providers: operatorProviders}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := NewCatalog()
	catalog.SetEnrich(store.Enrich())
	enriched := func(provider, id string, reported Model) Model {
		t.Helper()
		catalog.LoadEntry(provider, []Model{{ID: id, ContextWindow: reported.ContextWindow, ToolsKnown: reported.ToolsKnown, SupportsTools: reported.SupportsTools}}, time.Now())
		return catalog.ModelOrID(provider, id)
	}
	cases := []struct {
		name         string
		provider, id string
		reported     Model
		want         int
		src          WindowSource
	}{
		{"the operator's file, with its reserve", "ollama", "qwen3:32b", Model{}, 40960, WindowFile},
		{"Ollama's own report", "ollama", "glm-5.3:cloud", Model{ContextWindow: 1048576}, 1048576, WindowOllama},
		{"the bound vendor's declaration (coding plan)", "zai", "glm-5.3", Model{}, 1000000, WindowCatalog},
		{"the bound vendor's declaration (OpenRouter, exact key)", "openrouter", "z-ai/glm-5.3", Model{}, 1048576, WindowCatalog},
		{"the residual table, for a local family", "ollama", "llama3.1:8b", Model{}, 131072, WindowTable},
		{"the cross minimum, labelled, for an unbound provider without a report", "ollama", "glm-5.3:cloud", Model{}, 131072, WindowCatalogMin},
		{"the 128K default", "ollama", "hf.co/nobody/model-GGUF:IQ4_XS", Model{}, DefaultContextWindow, WindowFallback},
	}
	for _, c := range cases {
		m := enriched(c.provider, c.id, c.reported)
		w, r, src := Resolve(m, store.Limits())
		wantReserve := 0
		if c.src == WindowFile && c.id == "qwen3:32b" {
			wantReserve = 8192
		}
		if w != c.want || src != c.src || r != wantReserve {
			t.Errorf("%s: %s/%s = %d/%d/%s; want %d/%d/%s (scope %q)", c.name, c.provider, c.id, w, r, src, c.want, wantReserve, c.src, m.CatalogScope)
		}
	}
}

// The residual table keeps only what the catalog cannot resolve: every
// row's id must come back unknown from the pin (absent, or a cross match
// below the run floor), and the table stays small.
func TestResidualTableStaysLocal(t *testing.T) {
	ix, err := modelsdev.Bundled()
	if err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	if n := len(builtinLimits); n < 1 || n > 9 {
		t.Fatalf("the residual table holds %d rows; it is meant for the local families and embedding models only (≤ 9)", n)
	}
	for _, row := range builtinLimits {
		r := ix.Lookup(modelsdev.Binding{}, row.prefix, SnapshotFloor)
		if r.Scope != modelsdev.ScopeUnknown {
			t.Errorf("residual row %q is answered by the catalog (%s, %d) — the catalog's row now; delete it", row.prefix, r.Scope, r.Context)
		}
		if r0 := ix.Lookup(modelsdev.Binding{}, row.prefix, 0); row.prefix == "nomic-embed-text" && r0.Scope != modelsdev.ScopeCross {
			t.Errorf("nomic-embed-text's reason to stay (a cross match below the floor) no longer holds: %+v", r0)
		}
	}
}

// Every id a removed row covered on the operator's machine (recorded
// 2026-12-07 from the daemon's catalog) still resolves — through the
// provider's report, a bound vendor or a cross match — never to the
// default because the row is gone.
func TestRemovedRowsStillResolve(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	store := pinStore(t, operatorProviders)
	catalog := NewCatalog()
	catalog.SetEnrich(store.Enrich())
	// z.ai, bound: every model the plan lists was a hand row.
	for _, id := range []string{"glm-4.5", "glm-4.5-air", "glm-4.6", "glm-4.7", "glm-5", "glm-5-turbo", "glm-5.1", "glm-5.2", "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.3-flashx-legal"} {
		catalog.LoadEntry("zai", []Model{{ID: id}}, time.Now())
		if w, src := ResolveWindow(catalog.ModelOrID("zai", id), store.Limits()); src != WindowCatalog || w <= 0 {
			t.Errorf("zai/%s = %d/%s; want the bound catalog", id, w, src)
		}
	}
	// Ollama, unbound: with the report Ollama gives on the operator's
	// machine, and without it.
	ollama := []string{"glm-5.3:cloud", "glm-5.3-flash:cloud", "glm-5.2:cloud", "gemini-3-flash-preview:cloud", "minimax-m2.7:cloud", "nemotron-3-super:cloud", "qwen3-vl:30b", "qwen3-vl:latest", "nomic-embed-text:latest"}
	var reported []Model
	for _, id := range ollama {
		reported = append(reported, Model{ID: id, ContextWindow: 2048}) // any report: Ollama's own word is first
	}
	catalog.LoadEntry("ollama", reported, time.Now())
	for _, id := range ollama {
		if w, src := ResolveWindow(catalog.ModelOrID("ollama", id), store.Limits()); src != WindowOllama || w != 2048 {
			t.Errorf("ollama/%s with a report = %d/%s", id, w, src)
		}
	}
	var bare []Model
	for _, id := range ollama {
		bare = append(bare, Model{ID: id})
	}
	catalog.LoadEntry("ollama", bare, time.Now())
	want := map[string]struct {
		w   int
		src WindowSource
	}{
		"glm-5.3:cloud":                {131072, WindowCatalogMin},
		"glm-5.3-flash:cloud":          {262000, WindowCatalogMin}, // the cross minima are the pin's, measured 2026-12-07 through this chain
		"glm-5.2:cloud":                {200000, WindowCatalogMin},
		"gemini-3-flash-preview:cloud": {256000, WindowCatalogMin},
		"minimax-m2.7:cloud":           {180000, WindowCatalogMin},
		"nemotron-3-super:cloud":       {262144, WindowCatalogMin},
		"qwen3-vl:30b":                 {262144, WindowCatalogMin},
		"qwen3-vl:latest":              {262144, WindowCatalogMin},
		"nomic-embed-text:latest":      {2048, WindowTable}, // its cross match is below the floor: the residual row answers
	}
	for _, id := range ollama {
		w, src := ResolveWindow(catalog.ModelOrID("ollama", id), store.Limits())
		if wv, ok := want[id]; !ok || w != wv.w || src != wv.src {
			t.Errorf("ollama/%s without a report = %d/%s; want %d/%s", id, w, src, wv.w, wv.src)
		}
	}
}
