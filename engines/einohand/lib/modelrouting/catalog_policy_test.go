package modelrouting

import (
	"context"
	"os"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	modelstore "zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestModelProposalPolicy(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "http://127.0.0.1:11434/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	provider, _ := store.Lookup("p")
	models := []providers.Model{{ID: "local", Tier: "local", ToolsKnown: true, SupportsTools: true}, {ID: "cloud", Tier: "cloud", ToolsKnown: true, SupportsTools: true}, {ID: "unknown", Tier: "local"}, {ID: "no-tools", Tier: "local", ToolsKnown: true}}
	for i := range models {
		models[i].ProviderFingerprint = providers.Fingerprint(provider)
	}
	catalog.Set("p", models)
	validate := ModelProposalValidator(catalog, store)
	for _, tc := range []struct {
		selected, model string
		valid           bool
	}{
		{"p/local", "p/local", true}, {"p/cloud", "p/cloud", true}, {"", "p/cloud", true},
		{"p/local", "p/cloud", false}, {"p/missing", "p/cloud", false}, {"", "p/unknown", false},
		{"", "p/no-tools", false}, {"", "p/missing", false}, {"", "other/model", false},
	} {
		err := validate(context.Background(), tc.selected, domain.IntentModelProposal{Agent: "researcher", Model: tc.model, Reason: "job"})
		if (err == nil) != tc.valid {
			t.Fatalf("selected %q, candidate %q: %v", tc.selected, tc.model, err)
		}
	}
	proposal := domain.IntentModelProposal{Agent: "researcher", Model: "p/local"}
	if err := PreferredModelValidator(catalog, store, nil)(context.Background(), "", proposal); err == nil {
		t.Fatal("unpinned root ignored cloud preference")
	}
	if err := PreferredModelValidator(catalog, store, nil)(context.Background(), "p/cloud", proposal); err == nil {
		t.Fatal("cloud preference not enforced")
	}
	if err := PreferredModelValidator(catalog, store, nil)(context.Background(), "p/local", proposal); err != nil {
		t.Fatalf("local root raised: %v", err)
	}
	if err := PreferredModelValidator(catalog, store, []config.ProviderConfig{{Name: "p", PreferTier: "local"}})(context.Background(), "p/cloud", proposal); err != nil {
		t.Fatalf("local preference ignored: %v", err)
	}
	pins := PinnedModelPolicy(catalog, store)
	for _, tc := range []struct {
		root, pin string
		valid     bool
	}{
		{"p/local", "p/cloud", false}, {"p/local", "p/local", true}, {"p/local", "p/unknown", true},
		{"p/missing", "p/cloud", false}, {"p/missing", "p/missing", true}, {"p/cloud", "p/local", true},
	} {
		err := pins(tc.root, tc.pin)
		if (err == nil) != tc.valid {
			t.Fatalf("pin %q under %q: %v", tc.pin, tc.root, err)
		}
	}
	remotePaths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(remotePaths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	remote, err := providers.NewStore(remotePaths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "https://remote.example/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remote.Close)
	if ModelIsLocal(catalog, remote)("p/local") {
		t.Fatal("stale locality survived endpoint change")
	}
	if err := ModelProposalValidator(catalog, remote)(context.Background(), "p/local", domain.IntentModelProposal{Agent: "worker", Model: "p/local", Reason: "work"}); err == nil {
		t.Fatal("stale assignment accepted")
	}
}

func TestDeclaredProviderLocalityOnlyFillsUnknownModelMetadata(t *testing.T) {
	provider := providers.Provider{Name: "p", Type: "openai-compatible", BaseURL: "https://example.invalid/v1", Locality: "cloud"}
	catalog := providers.NewCatalog()
	catalog.Set("p", []providers.Model{{ID: "known-local", Tier: "local", ProviderFingerprint: providers.Fingerprint(provider)}, {ID: "unknown", ProviderFingerprint: providers.Fingerprint(provider)}})
	if got := ResolvedModelTier(catalog, provider, "known-local"); got != "local" {
		t.Fatalf("discovery lost precedence: %q", got)
	}
	if got := ResolvedModelTier(catalog, provider, "unknown"); got != "cloud" {
		t.Fatalf("declaration not used: %q", got)
	}
	changed := provider
	changed.BaseURL = "http://localhost:1234/v1"
	changed.Locality = "unknown"
	if got := ResolvedModelTier(catalog, changed, "known-local"); got != "unknown" {
		t.Fatalf("stale metadata reused: %q", got)
	}
}

func TestRestoredCatalogRetainsChatEligibility(t *testing.T) {
	path := t.TempDir() + "/catalog.db"
	db, err := modelstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	provider := providers.Provider{Name: "custom", Type: "openai-compatible", BaseURL: "http://localhost:8080/v1"}
	catalog := RestoreCatalog(db)
	catalog.Set(provider.Name, []providers.Model{{ID: "classifier", ChatCapability: providers.NonChatModel, ChatCapabilityFingerprint: providers.Fingerprint(provider)}})
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = modelstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	restored := RestoreCatalog(db).Snapshot().Models
	if len(restored) != 1 || restored[0].ChatEligibility(provider) != providers.NonChatModel || restored[0].ProviderFingerprint != "" {
		t.Fatalf("restored chat fact %+v", restored)
	}
	provider.BaseURL = "http://localhost:9090/v1"
	if capability := restored[0].ChatEligibility(provider); capability != providers.UnknownChatModel {
		t.Fatalf("stale metadata %q", capability)
	}
}
