package boot

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"zbot/shard/engine/config"

	"zbot/shard/engine/modelsdev"
	"zbot/shard/engine/providers"
)

// A `catalog:` that names no vendor is a warning naming the provider;
// a real one, or none, says nothing.
func TestUnknownCatalogBindingWarnsAtBoot(t *testing.T) {
	ix, err := modelsdev.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	list := []providers.Provider{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4", Catalog: "zai-coding-plan"},
		{Name: "gateway", Type: "openai-compatible", BaseURL: "https://gw.internal/v1", Catalog: "no-such-vendor"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
		{Name: "caps", Type: "openai-compatible", BaseURL: "https://x.example/v1", Catalog: "ZAI"}, // exact: the catalog's ids are case-sensitive
	}
	warnings := catalogBindingWarnings(list, ix)
	if len(warnings) != 2 {
		t.Fatalf("warnings = %q", warnings)
	}
	if !strings.Contains(warnings[0], `provider gateway: catalog: "no-such-vendor"`) || !strings.Contains(warnings[0], "qualify by address") {
		t.Fatalf("warning = %q", warnings[0])
	}
	if !strings.Contains(warnings[1], "provider caps") {
		t.Fatalf("warning = %q", warnings[1])
	}
	if got := catalogBindingWarnings(list, nil); len(got) != 3 {
		t.Fatalf("with no snapshot every declaration is unknown: %q", got)
	}
	if got := catalogBindingWarnings(nil, ix); got != nil {
		t.Fatalf("no providers, no warnings: %q", got)
	}
}

// The warning reaches the operator through the wiring the root installs.
// The function's own test above passed while nothing in production called
// it — so this one checks the call sites in boot.go too.
func TestCatalogBindingWarningIsWiredIntoTheRoot(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4", Catalog: "no-such-vendor"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	reportCatalogBindings(store, logf)()
	if len(logged) != 1 || !strings.Contains(logged[0], `provider zai: catalog: "no-such-vendor"`) {
		t.Fatalf("logged %q", logged)
	}
	// The wiring's call site: boot.Run calls wireCatalogReports, and
	// wireCatalogReports (catalog.go) makes each call — for every build
	// (23: the reports describe providers, not an engine).
	root, err := os.ReadFile("boot.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(root), "wireCatalogReports(reg, provStore, catalog, prod.Name)") {
		t.Errorf("boot.Run does not call wireCatalogReports — the warning would be a function nobody calls")
	}
	src, err := os.ReadFile("catalog.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{"reportCatalogBindings(provStore, logf)", "reportBindings()", "provStore.SetOnSnapshotChange(", "watchAgentEffort(reg, analysisEffortLevels(catalog), logf)", "provStore.CatalogError()"} {
		if !strings.Contains(string(src), call) {
			t.Errorf("wireCatalogReports does not call %s — the warning would be a function nobody calls", call)
		}
	}
}
