package modelrouting

import (
	"sort"
	"strings"

	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
)

// The cheapest configured model (35b): the one a small background job
// uses — today the writer of the skill index's semantic fields. The
// owner's rule: the cheapest configured model writes them. An
// operator's `skills.semantic_model` wins when it names a configured
// model; else a local-tier model is free (the smallest window among
// them); else the lowest input price the model-metadata snapshot
// publishes. A model that publishes no price never wins by price, and
// an embedding model never wins at all — it answers no chat. Only the
// models of the providers configured right now qualify: an entry whose
// fingerprint was stamped by another configuration is stale; an unstamped
// one (every non-Ollama provider's listing) belongs to the provider it is
// listed under.

// CheapestConfigured names the model ("provider/model"), or "" and the
// reason nothing was chosen.
func CheapestConfigured(catalog *providers.Catalog, store *providers.Store, override string) (string, string) {
	if catalog == nil || store == nil {
		return "", "no model is configured"
	}
	var models []pricedModel
	for _, m := range catalog.Snapshot().Models {
		provider, err := store.Lookup(m.Provider)
		if err != nil || (m.ProviderFingerprint != "" && m.ProviderFingerprint != providers.Fingerprint(provider)) {
			continue // no such provider, or an entry another configuration stamped
		}
		if provider.IsAccountBacked() && override != m.Provider+"/"+m.ID {
			continue
		}
		tier := m.Tier
		if tier != "local" && tier != "cloud" {
			tier = provider.Locality
		}
		if tier != "local" && tier != "cloud" {
			tier = ""
		}
		window, _ := providers.ResolveWindow(providers.Model{ID: m.ID, ContextWindow: m.ContextWindow, CatalogScope: m.CatalogScope, CatalogContext: m.CatalogContext, CatalogContextMin: m.CatalogContextMin}, store.Limits())
		models = append(models, pricedModel{Provider: m.Provider, ID: m.ID, Tier: tier, Window: window})
	}
	if name, _, ok := strings.Cut(override, "/"); ok && store.IsAccountName(name) {
		for _, m := range models {
			if m.Provider+"/"+m.ID == override {
				return override, ""
			}
		}
		return "", "Selected ChatGPT account model is unavailable"
	}
	return pickCheapest(models, publishedPrice(store), override)
}

// pricedModel is one candidate; Window 0 = unknown.
type pricedModel struct {
	Provider, ID string
	Tier         string
	Window       int
}

// pickCheapest is the rule, over the candidates and a price lookup
// (input price per million tokens; false = none published).
func pickCheapest(all []pricedModel, price func(provider, id string) (float64, bool), override string) (string, string) {
	models := make([]pricedModel, 0, len(all))
	for _, m := range all { // an embedding model answers no chat
		if !strings.Contains(strings.ToLower(m.ID), "embed") {
			models = append(models, m)
		}
	}
	if override != "" {
		for _, m := range models {
			if m.Provider+"/"+m.ID == override {
				return override, ""
			}
		}
	}
	sort.SliceStable(models, func(i, j int) bool { // stable: a tie keeps name order
		a, b := models[i], models[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.ID < b.ID
	})
	// a local model is free: the smallest known window, an unknown one last
	best, found := -1, false
	for i, m := range models {
		if m.Tier != "local" {
			continue
		}
		if !found || (m.Window > 0 && (models[best].Window <= 0 || m.Window < models[best].Window)) {
			best, found = i, true
		}
	}
	if found {
		return models[best].Provider + "/" + models[best].ID, ""
	}
	// else the lowest published input price
	cheapest, priceOf := -1, 0.0
	for i, m := range models {
		p, ok := price(m.Provider, m.ID)
		if !ok {
			continue
		}
		if cheapest < 0 || p < priceOf {
			cheapest, priceOf = i, p
		}
	}
	if cheapest >= 0 {
		return models[cheapest].Provider + "/" + models[cheapest].ID, ""
	}
	if len(models) == 0 {
		return "", "no configured model qualifies; set skills.semantic_model: provider/model to name one"
	}
	return "", "no configured model publishes a price; set skills.semantic_model: provider/model to name one"
}

// publishedPrice reads a model's input price from the store's active
// model-metadata snapshot, through the provider's catalog binding.
func publishedPrice(store *providers.Store) func(provider, id string) (float64, bool) {
	return func(provider, id string) (float64, bool) {
		p, err := store.Lookup(provider)
		if err != nil {
			return 0, false
		}
		return catalogPrice(store.Metadata(), store.Binding(p), id)
	}
}

// catalogPrice is a bound model's published input price (per million
// tokens): the first of the binding's vendors that both lists the model
// and publishes a cost — a plan's endpoint may carry none while its
// sibling's entry does. A zero or absent cost is "none published".
func catalogPrice(ix *modelsdev.Index, b modelsdev.Binding, id string) (float64, bool) {
	for _, vendor := range b.Vendors {
		m, ok := ix.Model(vendor, id)
		if !ok || m.Cost == nil || m.Cost.Input <= 0 {
			continue
		}
		return m.Cost.Input, true
	}
	return 0, false
}
