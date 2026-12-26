package modelrouting

import (
	"context"
	"fmt"
	"strings"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

// PreferredModelValidator enforces the configured tier preference for an
// unpinned suggestion when no root is selected or the root is known cloud.
// Local and unknown roots remain restricted; explicit pins bypass it.
func PreferredModelValidator(catalog *providers.Catalog, store *providers.Store, configs []config.ProviderConfig) func(context.Context, string, domain.IntentModelProposal) error {
	base := ModelProposalValidator(catalog, store)
	preferences := make(map[string]string, len(configs))
	for _, cfg := range configs {
		preferences[cfg.Name] = cfg.PreferTier
	}
	return func(ctx context.Context, selected string, proposal domain.IntentModelProposal) error {
		if err := base(ctx, selected, proposal); err != nil {
			return err
		}
		if selected != "" {
			rootProvider, rootModel, ok := strings.Cut(selected, "/")
			if !ok {
				return nil
			}
			root, err := store.Lookup(rootProvider)
			if err != nil || ResolvedModelTier(catalog, root, rootModel) != "cloud" {
				return nil
			}
		}
		providerName, modelID, ok := strings.Cut(proposal.Model, "/")
		if !ok || preferences[providerName] == "local" {
			return nil
		}
		provider, err := store.Lookup(providerName)
		if err != nil || ResolvedModelTier(catalog, provider, modelID) != "local" {
			return nil
		}
		for _, candidate := range catalog.Snapshot().Models {
			tier := candidate.Tier
			if tier != "local" && tier != "cloud" {
				tier = provider.Locality
			}
			if candidate.Provider == providerName && candidate.ID != modelID && candidate.ProviderFingerprint == providers.Fingerprint(provider) && candidate.ToolsKnown && candidate.SupportsTools && tier == "cloud" {
				return fmt.Errorf("cloud-preferred provider has a catalogued tool-capable cloud model")
			}
		}
		return nil
	}
}
