package modelrouting

import (
	"os"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

func newBudget(t *testing.T, catalog *providers.Catalog, entries map[string]providers.LimitEntry) func(string, string) (int, error) {
	t.Helper()
	home := t.TempDir()
	paths := config.NewPaths(home)
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if entries != nil {
		if err := providers.WriteLimitsFile(paths.ProvidersDir, entries); err != nil {
			t.Fatal(err)
		}
	}
	// z.ai's coding-plan endpoint binds the provider to the catalog (the real
	// pin); Ollama stays unbound. The catalog reads gain the snapshot's facts.
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	catalog.SetEnrich(store.Enrich())
	// The store opens an fsnotify watcher on the providers directory — one
	// inotify instance per store, against a kernel cap of 128 per user.
	// Closing it is not optional: five leaked watchers here starved every
	// later test in the package of instances ("too many open files").
	t.Cleanup(store.Close)
	return ModelInputBudget(store, catalog)
}

// TestModelInputBudgetRule pins the single rule: window from file →
// provider → catalog → table → catalog-min → 128K, minus 64K (or the
// entry's reserve). This is the "limit 1" regression and the
// resolution-order contract in one.
func TestModelInputBudgetRule(t *testing.T) {
	catalog := providers.NewCatalog()
	catalog.Set("zai", []providers.Model{{ID: "glm-5.3"}, {ID: "glm-5.1"}, {ID: "mystery"}})
	catalog.Set("ollama", []providers.Model{{ID: "llama3.1:8b", ContextWindow: 131072}})

	t.Run("the bound catalog, then minus the default reserve", func(t *testing.T) {
		b := newBudget(t, catalog, nil)
		if got, _ := b("zai", "glm-5.3"); got != 1000000-64000 {
			t.Fatalf("glm-5.3 = %d, want %d (z.ai's published 1,000,000)", got, 1000000-64000)
		}
		if got, _ := b("zai", "glm-5.1"); got != 202752-64000 {
			t.Fatalf("glm-5.1 = %d, want %d", got, 202752-64000)
		}
	})
	t.Run("provider window beats table", func(t *testing.T) {
		b := newBudget(t, catalog, nil)
		if got, _ := b("ollama", "llama3.1:8b"); got != 131072-64000 {
			t.Fatalf("llama = %d", got)
		}
	})
	t.Run("unknown model uses the 128K default", func(t *testing.T) {
		b := newBudget(t, catalog, nil)
		if got, _ := b("zai", "mystery"); got != 128000-64000 {
			t.Fatalf("mystery = %d, want 64000", got)
		}
	})
	t.Run("file entry overrides window and may set its own reserve", func(t *testing.T) {
		b := newBudget(t, catalog, map[string]providers.LimitEntry{"glm-5.3*": {Window: 1048576, Reserve: 32000}})
		if got, _ := b("zai", "glm-5.3"); got != 1048576-32000 {
			t.Fatalf("file entry = %d, want %d", got, 1048576-32000)
		}
	})
	t.Run("degenerate window is a named error, never 1", func(t *testing.T) {
		b := newBudget(t, catalog, map[string]providers.LimitEntry{"glm-5.3*": {Window: 70000, Reserve: 64000}})
		got, err := b("zai", "glm-5.3")
		if err == nil || got != 0 || !strings.Contains(err.Error(), "zai/glm-5.3") || !strings.Contains(err.Error(), "70000") {
			t.Fatalf("want a named configuration error, got %d %v", got, err)
		}
	})
}
