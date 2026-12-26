package modelrouting

import (
	"os"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
)

// The cheapest configured model (35b): the one a small background job
// uses — the skill index's semantic fields. Tests first (failed on
// alpha-hand b7715c9: pickCheapest undefined).

func TestPickCheapest(t *testing.T) {
	price := func(table map[string]float64) func(string, string) (float64, bool) {
		return func(provider, id string) (float64, bool) {
			p, ok := table[provider+"/"+id]
			return p, ok
		}
	}
	models := []pricedModel{
		{Provider: "ollama", ID: "big", Tier: "local", Window: 32000},
		{Provider: "ollama", ID: "tiny", Tier: "local", Window: 8000},
		{Provider: "ollama", ID: "embed", Tier: "local", Window: 2000}, // never: an embedding model answers no chat
		{Provider: "a", ID: "x", Tier: "cloud", Window: 200000},
		{Provider: "b", ID: "y", Tier: "cloud", Window: 200000},
		{Provider: "c", ID: "noprice", Tier: "cloud", Window: 200000},
	}
	prices := price(map[string]float64{"a/x": 0.10, "b/y": 0.05})

	// a local model is free: the smallest window among them
	if got, why := pickCheapest(models, prices, ""); got != "ollama/tiny" || why != "" {
		t.Fatalf("local: %q %q", got, why)
	}
	// an override names one outright
	if got, _ := pickCheapest(models, prices, "a/x"); got != "a/x" {
		t.Fatalf("override: %q", got)
	}
	// an override naming nothing configured falls back to the automatic choice
	if got, _ := pickCheapest(models, prices, "nope/missing"); got != "ollama/tiny" {
		t.Fatalf("a bad override: %q", got)
	}
	// no local: the lowest published input price; ties keep name order
	cloud := models[3:]
	if got, why := pickCheapest(cloud, prices, ""); got != "b/y" || why != "" {
		t.Fatalf("cloud: %q %q", got, why)
	}
	tie := price(map[string]float64{"a/x": 0.05, "b/y": 0.05})
	if got, _ := pickCheapest(cloud, tie, ""); got != "a/x" {
		t.Fatalf("tie: %q", got)
	}
	// nothing publishes a price: no model, and the note names the way out
	if got, why := pickCheapest([]pricedModel{{Provider: "c", ID: "noprice", Tier: "cloud"}}, prices, ""); got != "" || !strings.Contains(why, "skills.semantic_model") {
		t.Fatalf("no price: %q %q", got, why)
	}
	// nothing at all
	if got, why := pickCheapest(nil, prices, ""); got != "" || !strings.Contains(why, "no configured model qualifies") {
		t.Fatalf("none: %q %q", got, why)
	}
	// a local model of unknown window loses to a known one, but still beats a priced cloud model
	unknown := []pricedModel{{Provider: "l", ID: "u", Tier: "local"}, {Provider: "a", ID: "x", Tier: "cloud", Window: 2000}}
	if got, _ := pickCheapest(unknown, prices, ""); got != "l/u" {
		t.Fatalf("unknown window: %q", got)
	}
	unknown = append(unknown, pricedModel{Provider: "l", ID: "k", Tier: "local", Window: 4096})
	if got, _ := pickCheapest(unknown, prices, ""); got != "l/k" {
		t.Fatalf("known beats unknown: %q", got)
	}
	// an embedding model alone is no choice at all
	if got, why := pickCheapest([]pricedModel{{Provider: "l", ID: "nomic-embed-text", Tier: "local"}}, prices, ""); got != "" || why == "" {
		t.Fatalf("embedding only: %q %q", got, why)
	}
}

func TestCatalogPrice(t *testing.T) {
	ix := modelsdev.NewIndex(&modelsdev.Document{Vendors: map[string]*modelsdev.Vendor{
		"v": {ID: "v", API: "https://api.v.test/v1", Models: map[string]*modelsdev.Model{
			"m":          {ID: "m", Cost: &modelsdev.Cost{Input: 0.25, Output: 1}},
			"free":       {ID: "free", Cost: &modelsdev.Cost{Input: 0, Output: 0}},
			"priced-nil": {ID: "priced-nil"},
		}},
	}}, modelsdev.Meta{Source: "test"})
	// a plan's endpoint lists the model without a cost; its sibling's entry does
	plan := modelsdev.NewIndex(&modelsdev.Document{Vendors: map[string]*modelsdev.Vendor{
		"plan": {ID: "plan", Models: map[string]*modelsdev.Model{"c": {ID: "c"}}},
		"paid": {ID: "paid", Models: map[string]*modelsdev.Model{"c": {ID: "c", Cost: &modelsdev.Cost{Input: 0.4}}}},
	}}, modelsdev.Meta{Source: "test"})
	if pr, ok := catalogPrice(plan, modelsdev.Binding{Vendors: []string{"plan", "paid"}}, "c"); !ok || pr != 0.4 {
		t.Fatalf("the sibling's price: %v %v", pr, ok)
	}
	if p, ok := catalogPrice(ix, modelsdev.Binding{Vendors: []string{"v"}, How: modelsdev.BindExplicit}, "m"); !ok || p != 0.25 {
		t.Fatalf("bound: %v %v", p, ok)
	}
	// a zero price is "no published price" — free models win by tier, never by price
	if _, ok := catalogPrice(ix, modelsdev.Binding{Vendors: []string{"v"}}, "free"); ok {
		t.Fatal("a zero price counted")
	}
	if _, ok := catalogPrice(ix, modelsdev.Binding{Vendors: []string{"v"}}, "priced-nil"); ok {
		t.Fatal("a nil cost counted")
	}
	if _, ok := catalogPrice(ix, modelsdev.Binding{How: modelsdev.BindUnbound}, "m"); ok {
		t.Fatal("an unbound provider has a price")
	}
	if _, ok := catalogPrice(nil, modelsdev.Binding{Vendors: []string{"v"}}, "m"); ok {
		t.Fatal("no snapshot, a price")
	}
}

// TestCheapestConfiguredOverARealStore: the policy over a store and a
// catalog — without a snapshot nothing publishes a price, so the
// override is the way; it needs only a configured provider.
func TestCheapestConfiguredOverARealStore(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "http://127.0.0.1:9/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	// a non-Ollama provider's listing is never stamped — its models are the
	// provider's own all the same
	catalog.Set("p", []providers.Model{{ID: "m", ToolsKnown: true, SupportsTools: true}})

	// the bundled snapshot is loaded, but a loopback address binds to no
	// vendor: nothing publishes a price
	if got, why := CheapestConfigured(catalog, store, ""); got != "" || !strings.Contains(why, "skills.semantic_model") {
		t.Fatalf("no price: %q %q", got, why)
	}
	if got, why := CheapestConfigured(catalog, store, "p/m"); got != "p/m" || why != "" {
		t.Fatalf("override: %q %q", got, why)
	}
	// a catalog entry left by an earlier configuration never qualifies — not
	// even for the override: its fingerprint no longer matches the provider
	stale := providers.NewCatalog()
	stale.Set("p", []providers.Model{{ID: "old", ToolsKnown: true, SupportsTools: true, ProviderFingerprint: "another-configuration"}})
	if got, why := CheapestConfigured(stale, store, "p/old"); got != "" || !strings.Contains(why, "skills.semantic_model") {
		t.Fatalf("a stale entry: %q %q", got, why)
	}
	// a nil store or catalog is no choice
	if got, why := CheapestConfigured(nil, store, ""); got != "" || !strings.Contains(why, "no model is configured") {
		t.Fatalf("nil catalog: %q %q", got, why)
	}
	if got, why := CheapestConfigured(catalog, nil, "p/m"); got != "" || !strings.Contains(why, "no model is configured") {
		t.Fatalf("nil store: %q %q", got, why)
	}
}
