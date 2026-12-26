package modelrouting

import (
	"os"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

func TestRestrictedModelReadmitsEveryCall(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "http://localhost:1234/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	entry := providers.Model{ID: "m", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}
	catalog.Set("p", []providers.Model{entry})
	admit := RestrictedModelAdmission(catalog, ps)
	calls := 0
	invoke := func(providers.Provider, string) error { calls++; return nil }
	if err := admit(t.Context(), p, "m", false, invoke); err != nil {
		t.Fatal(err)
	}
	entry.Tier = "cloud"
	catalog.Set("p", []providers.Model{entry})
	if err := admit(t.Context(), p, "m", false, invoke); err == nil || calls != 1 {
		t.Fatalf("cloud call admitted: %v, calls=%d", err, calls)
	}
	if err := admit(t.Context(), p, "m", true, invoke); err == nil || calls != 1 {
		t.Fatal("cloud accepted for unknown-root exception")
	}
	entry.Tier = "unknown"
	catalog.Set("p", []providers.Model{entry})
	if err := admit(t.Context(), p, "m", true, invoke); err != nil {
		t.Fatalf("original unknown model rejected: %v", err)
	}
	if err := admit(t.Context(), p, "m", false, invoke); err == nil {
		t.Fatal("local-only admitted unknown model")
	}
	entry.Tier = "local"
	catalog.Set("p", []providers.Model{entry})
	err = admit(t.Context(), p, "m", false, func(providers.Provider, string) error {
		entry.Tier = "cloud"
		catalog.Set("p", []providers.Model{entry})
		return nil
	})
	if err == nil {
		t.Fatal("in-flight tier change accepted")
	}
}
