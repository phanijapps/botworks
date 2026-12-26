package boot

import (
	"os"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
)

// The root lends catalogued models the snapshot's facts: a model on a
// bound provider reads its declared limits and capabilities from
// catalog reads — with the real pin.
func TestRestoreCatalogWiresTheFacts(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	wireCatalogFacts(catalog, store)
	catalog.LoadEntry("zai", []providers.Model{{ID: "glm-5.3"}}, time.Now())
	m, ok := catalog.Lookup("zai", "glm-5.3")
	if !ok || m.CatalogScope != modelsdev.ScopeBound || m.CatalogContext != 1000000 || m.CatalogOutput != 131072 || len(m.CatalogEffortLevels) != 3 {
		t.Fatalf("zai/glm-5.3 through the wired catalog = %+v", m)
	}
	if m.ProviderFingerprint != "" || m.ToolsKnown {
		t.Fatalf("the wiring stamped a routing input: %+v", m)
	}
}
