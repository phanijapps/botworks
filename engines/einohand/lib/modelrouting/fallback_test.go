package modelrouting

import (
	"context"
	"os"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

func TestLocalFallbackRequiresCurrentEligibleLocalModel(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "cloud", Type: "openai-compatible", BaseURL: "http://localhost:1111/v1"}, {Name: "local", Type: "openai-compatible", BaseURL: "http://localhost:2222/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	cloud, _ := ps.Lookup("cloud")
	local, _ := ps.Lookup("local")
	catalog := providers.NewCatalog()
	catalog.Set("cloud", []providers.Model{{ID: "c", Tier: "cloud", ToolsKnown: true, SupportsTools: true, ProviderFingerprint: providers.Fingerprint(cloud)}})
	entry := providers.Model{ID: "l", Tier: "local", ToolsKnown: true, SupportsTools: true, ProviderFingerprint: providers.Fingerprint(local)}
	catalog.Set("local", []providers.Model{entry})
	fallback := LocalModelFallback(catalog, ps, func(string, string) (int, error) { return 10000, nil })
	selected, fingerprint := "", ""
	err = fallback(context.Background(), "cloud/c", "cloud/c", "worker", "", "", true, func(p providers.Provider, model, token string, limit int) error {
		selected = p.Name + "/" + model
		fingerprint = providers.RoutingFingerprint(p)
		return nil
	})
	if err != nil || selected != "local/l" {
		t.Fatalf("fallback=%s err=%v", selected, err)
	}
	entry.Tier = "cloud"
	catalog.Set("local", []providers.Model{entry})
	invoked := false
	err = fallback(context.Background(), "cloud/c", "cloud/c", "worker", selected, fingerprint, true, func(providers.Provider, string, string, int) error { invoked = true; return nil })
	if err == nil || invoked {
		t.Fatal("changed local model was reused")
	}
	entry.Tier, entry.ToolsKnown = "local", false
	catalog.Set("local", []providers.Model{entry})
	invoked = false
	err = fallback(context.Background(), "local/l", "cloud/c", "worker", selected, fingerprint, false, func(providers.Provider, string, string, int) error { invoked = true; return nil })
	if err != nil || !invoked {
		t.Fatalf("explicit local pin rejected: %v", err)
	}
	err = fallback(context.Background(), "local/l", "cloud/c", "worker", selected, fingerprint, true, func(providers.Provider, string, string, int) error { return nil })
	if err == nil {
		t.Fatal("unknown tool capability accepted for an unpinned assignment")
	}
	entry.ToolsKnown = true
	catalog.Set("local", []providers.Model{entry})
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- fallback(context.Background(), "cloud/c", "cloud/c", "worker", "", "", true, func(providers.Provider, string, string, int) error { close(entered); <-release; return nil })
	}() // ctx-ok: fixture releases the callback
	<-entered
	changed := make(chan struct{})
	go func() { entry.Tier = "cloud"; catalog.Set("local", []providers.Model{entry}); close(changed) }()
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Fatal("catalog update blocked by inference")
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("result accepted after locality changed")
	}
}
