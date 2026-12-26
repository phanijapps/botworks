package config

import (
	"strings"
	"testing"
)

const catalogBase = "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n"

func loadWith(t *testing.T, extra string) (Config, error) {
	t.Helper()
	_, paths := tempHome(t)
	writeConfig(t, paths, catalogBase+extra)
	return Load(paths)
}

// `model_catalog.url`: absent means the public catalog, empty disables
// the refresh, anything else must be https (http on loopback, for tests).
func TestModelCatalogURL(t *testing.T) {
	cfg, err := loadWith(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelCatalog.EffectiveURL() != DefaultModelCatalogURL || !cfg.ModelCatalog.RefreshEnabled() || cfg.ModelCatalog.URL != nil {
		t.Fatalf("absent section = %+v", cfg.ModelCatalog)
	}
	cfg, err = loadWith(t, "model_catalog:\n    url: \"\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelCatalog.EffectiveURL() != "" || cfg.ModelCatalog.RefreshEnabled() {
		t.Fatalf("empty url must disable the refresh: %+v", cfg.ModelCatalog)
	}
	for _, ok := range []string{"https://mirror.example/api.json", "http://127.0.0.1:9/api.json", "http://localhost:9/api.json", "http://[::1]:9/api.json"} {
		cfg, err = loadWith(t, "model_catalog:\n    url: '"+ok+"'\n")
		if err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
		if cfg.ModelCatalog.EffectiveURL() != ok {
			t.Fatalf("url = %q", cfg.ModelCatalog.EffectiveURL())
		}
	}
	for _, bad := range []string{"http://catalog.example/api.json", "ftp://x/y", "not a url", "/relative/path"} {
		_, err = loadWith(t, "model_catalog:\n    url: '"+bad+"'\n")
		if err == nil || !strings.Contains(err.Error(), "model_catalog.url") {
			t.Fatalf("%q: err = %v; want a model_catalog.url error", bad, err)
		}
	}
}

// A provider's `catalog:` is carried, never judged here: whether the
// vendor exists is asked of the active snapshot, where it is known.
func TestProviderCatalogFieldLoads(t *testing.T) {
	cfg, err := loadWith(t, "providers:\n    - name: zai\n      type: openai-compatible\n      base_url: https://api.z.ai/api/coding/paas/v4\n      catalog: zai-coding-plan\n    - name: ollama\n      type: openai-compatible\n      base_url: http://localhost:11434/v1\n      catalog: no-such-vendor\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 2 || cfg.Providers[0].Catalog != "zai-coding-plan" || cfg.Providers[1].Catalog != "no-such-vendor" {
		t.Fatalf("providers = %+v", cfg.Providers)
	}
}
