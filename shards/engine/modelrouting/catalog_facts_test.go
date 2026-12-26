package modelrouting

import (
	"context"
	"os"
	"strings"
	"testing"

	"zbot/shard/engine/config"
	"zbot/shard/engine/modelsdev"
	"zbot/shard/engine/providers"
	"zbot/zh/domain"
)

// enrichedCatalog builds the operator's shape against the real pin: z.ai
// bound by its coding-plan endpoint, Ollama unbound, the root's enricher
// installed.
func enrichedCatalog(t *testing.T) (*providers.Store, *providers.Catalog, []config.ProviderConfig) {
	t.Helper()
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	configs := []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4", Locality: "cloud"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}
	store, err := providers.NewStore(paths, config.Config{Providers: configs}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	catalog.SetEnrich(store.Enrich())
	return store, catalog, configs
}

// Until the per-provider model selection exists, a model on a non-Ollama
// provider is still refused for a tool-requiring proposal — at the
// fingerprint gate, before tools are consulted — even though the
// snapshot now declares its tools. Eligibility is that change's, by
// this evidence: making 427 OpenRouter ids eligible would evict the
// operator's own models from the analyst's 32-slot menu.
func TestANonOllamaModelIsStillRefusedUntilSelectionLands(t *testing.T) {
	store, catalog, configs := enrichedCatalog(t)
	catalog.Set("zai", []providers.Model{{ID: "glm-5.3"}})
	m, ok := catalog.Lookup("zai", "glm-5.3")
	if !ok || m.CatalogTools == nil || !*m.CatalogTools {
		t.Fatalf("the snapshot must declare the tools for the refusal to mean anything: %+v", m)
	}
	if m.ToolsKnown || m.SupportsTools || m.ProviderFingerprint != "" {
		t.Fatalf("enrichment changed a routing input: %+v", m)
	}
	err := ModelProposalValidator(catalog, store)(context.Background(), "", domain.IntentModelProposal{Agent: "researcher", Model: "zai/glm-5.3", Reason: "probe"})
	if err == nil || !strings.Contains(err.Error(), "not in provider catalog") {
		t.Fatalf("a non-Ollama model must still be refused at the fingerprint gate; got %v", err)
	}
	// The candidate list the analyst sees is likewise unchanged: no
	// non-Ollama entry enters it.
	for _, c := range IntentModelCatalog(catalog, store, configs) {
		if strings.HasPrefix(c.ID, "zai/") {
			t.Fatalf("a non-Ollama model entered the analyst's menu: %+v", c)
		}
	}
}

// Locality never comes from the snapshot: a bound model whose vendor
// says its weights are open is not thereby local, and a model Ollama
// reports as local stays local whatever the snapshot attributes.
func TestTierNeverComesFromTheSnapshot(t *testing.T) {
	store, catalog, _ := enrichedCatalog(t)
	catalog.Set("zai", []providers.Model{{ID: "glm-5.3"}, {ID: "glm-4.5"}}) // glm-4.5 is open-weights upstream
	ollama, _ := store.Lookup("ollama")
	local := ollama
	local.Locality = "local"
	catalog.Set("ollama", []providers.Model{
		{ID: "glm-5.3:cloud", Tier: "cloud", ProviderFingerprint: providers.Fingerprint(ollama)},
		{ID: "llama3.1:8b", Tier: "local", ProviderFingerprint: providers.Fingerprint(ollama)},
	})
	zai, _ := store.Lookup("zai")
	for _, id := range []string{"glm-5.3", "glm-4.5"} {
		if m, _ := catalog.Lookup("zai", id); m.CatalogScope != modelsdev.ScopeBound || m.Tier != "" {
			t.Fatalf("zai/%s: the snapshot wrote a tier: %+v", id, m)
		}
		if tier := ResolvedModelTier(catalog, zai, id); tier != zai.Locality {
			t.Fatalf("zai/%s tier = %q; want exactly the operator's declared locality %q — never the snapshot's word (open weights are not locality)", id, tier, zai.Locality)
		}
	}
	if tier := ResolvedModelTier(catalog, ollama, "glm-5.3:cloud"); tier != "cloud" {
		t.Fatalf("Ollama's cloud report = %q", tier)
	}
	if tier := ResolvedModelTier(catalog, ollama, "llama3.1:8b"); tier != "local" {
		t.Fatalf("Ollama's local report = %q", tier)
	}
}
