// Package modelrouting is the model-selection policy domain: which model
// may run for a given agent and purpose, under what locality constraint,
// with what input budget — and how a run falls back when the chosen model
// is not admissible.
//
// Every function here is pure policy over (providers.Catalog, providers.Store)
// and returns a func the engine or the intent router calls back. Nothing in
// this package dials a model or knows which engine runs it: the engine's
// admission and fallback types are plain func types, so the root passes
// these through unchanged. That is deliberate — routing policy must stay
// engine-agnostic and testable without an engine.
//
// Moved verbatim from the old composition root (model_catalog.go, restricted_model.go,
// local_fallback.go, model_preference.go, modelbudget.go,
// execution_defaults.go), where it lived untested behind main's package
// boundary. Fail-closed is the house rule: an unknown capability or
// locality is a refusal, never a silent default.
package modelrouting

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// ModelProposalValidator fails closed if catalog capability or locality is
// unknown: model suggestions are refused, never defaulted. Explicit
// selections and agent pins continue through their existing path.
func ModelProposalValidator(catalog *providers.Catalog, store *providers.Store) func(context.Context, string, domain.IntentModelProposal) error {
	return func(ctx context.Context, selected string, p domain.IntentModelProposal) error {
		provider, id, ok := strings.Cut(p.Model, "/")
		if !ok || provider == "" || id == "" || catalog == nil || store == nil {
			return fmt.Errorf("invalid model")
		}
		model, found := boundModel(catalog, store, provider, id)
		if !found {
			return fmt.Errorf("not in provider catalog")
		}
		if !model.ToolsKnown || !model.SupportsTools {
			return fmt.Errorf("tool capability is unsupported or unknown")
		}
		resolved, _, err := store.ResolvedLookup(ctx, provider)
		if err != nil || model.ProviderFingerprint != providers.Fingerprint(resolved) {
			return fmt.Errorf("provider unavailable")
		}
		if resolved.IsAccountBacked() && selected != p.Model {
			return fmt.Errorf("ChatGPT plan model requires explicit selection")
		}
		if sp, _, ok := strings.Cut(selected, "/"); ok && sp != provider {
			if store.IsAccountName(sp) {
				return fmt.Errorf("cannot change account-backed connection")
			}
		}
		tier := ResolvedModelTier(catalog, resolved, id)
		if tier != "local" && tier != "cloud" {
			return fmt.Errorf("model locality is unknown")
		}
		if selected != "" && selected != p.Model {
			sp, sm, valid := strings.Cut(selected, "/")
			parent, parentErr := store.Lookup(sp)
			if (!valid || parentErr != nil || ResolvedModelTier(catalog, parent, sm) != "cloud") && tier == "cloud" {
				return fmt.Errorf("explicit selection does not permit raising to cloud")
			}
		}
		return nil
	}
}

// PinnedModelPolicy refuses an agent model pin that would raise a local or
// unknown selection to cloud; a root that already selected cloud, or an
// unchanged model, passes.
func PinnedModelPolicy(catalog *providers.Catalog, store *providers.Store) func(string, string) error {
	return func(root, pin string) error {
		if root == pin {
			return nil
		}
		rp, rm, ok := strings.Cut(root, "/")
		if !ok || catalog == nil {
			return fmt.Errorf("cannot establish selected model locality")
		}
		selected, selectedErr := store.Lookup(rp)
		if store.IsAccountName(rp) {
			return fmt.Errorf("account-backed selection cannot change connection")
		}
		pp0, _, _ := strings.Cut(pin, "/")
		if store.IsAccountName(pp0) {
			return fmt.Errorf("ChatGPT plan model requires explicit selection")
		}
		if selectedErr == nil && ResolvedModelTier(catalog, selected, rm) == "cloud" {
			return nil
		}
		pp, pm, valid := strings.Cut(pin, "/")
		candidate, candidateErr := store.Lookup(pp)
		if !valid || candidateErr != nil || ResolvedModelTier(catalog, candidate, pm) != "local" {
			return fmt.Errorf("agent model pin cannot raise a local or unknown selection to cloud")
		}
		return nil
	}
}

// SafeModelID reports whether a qualified model id is safe to pass
// through to providers and the model router (letters, digits, . _ : / @ -).
func SafeModelID(id string) bool {
	for _, r := range id {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._:/@-", r) {
			return false
		}
	}
	return true
}

// ModelIsLocal reports whether a qualified model resolves to the local
// tier; unknown is false (fail closed).
func ModelIsLocal(catalog *providers.Catalog, store *providers.Store) func(string) bool {
	return func(qualified string) bool {
		p, m, ok := strings.Cut(qualified, "/")
		if !ok || catalog == nil {
			return false
		}
		provider, err := store.Lookup(p)
		return err == nil && ResolvedModelTier(catalog, provider, m) == "local"
	}
}

// BindRoutingModel resolves a qualified model to its provider routing
// fingerprint and tier for binding a run to an exact provider identity.
func BindRoutingModel(catalog *providers.Catalog, store *providers.Store) func(context.Context, string) (string, string, error) {
	return func(ctx context.Context, qualified string) (string, string, error) {
		p, m, ok := strings.Cut(qualified, "/")
		if !ok || p == "" || m == "" {
			return "", "", fmt.Errorf("invalid model")
		}
		provider, _, err := store.ResolvedLookup(ctx, p)
		if err != nil {
			return "", "", err
		}
		tier := ResolvedModelTier(catalog, provider, m)
		if tier != "cloud" && tier != "local" {
			tier = "unknown"
		}
		return providers.RoutingFingerprint(provider), tier, nil
	}
}

func boundModel(catalog *providers.Catalog, store *providers.Store, provider, model string) (providers.Model, bool) {
	if catalog == nil || store == nil {
		return providers.Model{}, false
	}
	entry, ok := catalog.Lookup(provider, model)
	current, err := store.Lookup(provider)
	return entry, ok && err == nil && entry.ProviderFingerprint != "" && entry.ProviderFingerprint == providers.Fingerprint(current)
}

// ResolvedLocalModel is the engine's local-tier predicate over a resolved
// provider and model.
func ResolvedLocalModel(catalog *providers.Catalog) func(providers.Provider, string) bool {
	return func(provider providers.Provider, model string) bool {
		return ResolvedModelTier(catalog, provider, model) == "local"
	}
}

// ResolvedModelTier resolves a model's tier: the catalog entry when its
// fingerprint matches the provider, else the provider's declared locality.
func ResolvedModelTier(catalog *providers.Catalog, provider providers.Provider, model string) string {
	if catalog != nil {
		entry, ok := catalog.Lookup(provider.Name, model)
		if ok && entry.ProviderFingerprint != "" && entry.ProviderFingerprint == providers.Fingerprint(provider) && (entry.Tier == "local" || entry.Tier == "cloud") {
			return entry.Tier
		}
	}
	return provider.Locality
}

// RestoreCatalog builds the model catalog over the store's persisted
// entries (warm restarts; zero provider traffic). Windows persist with the
// entries, so a restarted daemon resolves limits before any refresh. It
// is policy over (Catalog, Store) — the catalog's persistence rule — and
// lives here, beside the selection policy that reads the catalog.
func RestoreCatalog(db *store.Store) *providers.Catalog {
	catalog := providers.NewCatalog()
	if entries, err := db.LoadCatalog(); err == nil {
		for _, e := range entries {
			models := make([]providers.Model, 0, len(e.Models))
			for _, m := range e.Models {
				models = append(models, providers.Model{ID: m.ID, DisplayName: m.DisplayName, ContextWindow: m.ContextWindow, ToolsKnown: m.ToolsKnown, SupportsTools: m.SupportsTools, Tier: m.Tier, ProviderFingerprint: m.ProviderFingerprint, ChatCapability: m.ChatCapability, ChatCapabilityFingerprint: m.ChatCapabilityFingerprint, ThinkingKnown: m.ThinkingKnown, ThinkingEfforts: m.ThinkingEfforts})
			}
			catalog.LoadEntry(e.Provider, models, e.RefreshedAt)
		}
		log.Printf("zbotd: model catalog restored (%d provider(s) from last refresh)", len(entries))
	}
	catalog.OnSet(func(provider string, models []providers.Model, refreshedAt time.Time) {
		entries := make([]store.CatalogModel, 0, len(models))
		for _, m := range models {
			entries = append(entries, store.CatalogModel{ID: m.ID, DisplayName: m.DisplayName, ContextWindow: m.ContextWindow, ToolsKnown: m.ToolsKnown, SupportsTools: m.SupportsTools, Tier: m.Tier, ProviderFingerprint: m.ProviderFingerprint, ChatCapability: m.ChatCapability, ChatCapabilityFingerprint: m.ChatCapabilityFingerprint, ThinkingKnown: m.ThinkingKnown, ThinkingEfforts: m.ThinkingEfforts})
		}
		if err := db.SaveCatalogEntry(provider, entries, refreshedAt); err != nil {
			log.Printf("zbotd: catalog persist for %q failed: %v", provider, err)
		}
	})
	return catalog
}
