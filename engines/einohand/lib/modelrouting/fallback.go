package modelrouting

import (
	"context"
	"errors"
	"sort"
	"strings"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

// LocalModelFallback admits a host-validated immutable local binding, then
// rechecks it after inference without holding global locks over the call.
func LocalModelFallback(catalog *providers.Catalog, store *providers.Store, budget InputBudget) Fallback {
	return func(ctx context.Context, root, assigned, agent, selected, expectedFingerprint string, requireTools bool, invoke func(providers.Provider, string, string, int) error) error {
		if catalog == nil || store == nil || budget == nil {
			return errors.New("fallback: local model policy unavailable")
		}
		assignedProvider, _, _ := strings.Cut(assigned, "/")
		var candidates []providers.CatalogModel
		for _, entry := range catalog.Snapshot().Models {
			if selected != "" && entry.Provider+"/"+entry.ID != selected {
				continue
			}
			if entry.Provider+"/"+entry.ID == assigned || (requireTools && (!entry.ToolsKnown || !entry.SupportsTools)) || !SafeModelID(entry.ID) {
				continue
			}
			p, err := store.Lookup(entry.Provider)
			if err != nil || entry.ProviderFingerprint == "" || entry.ProviderFingerprint != providers.Fingerprint(p) || (expectedFingerprint != "" && providers.RoutingFingerprint(p) != expectedFingerprint) {
				continue
			}
			tier := entry.Tier
			if tier != "local" && tier != "cloud" {
				tier = p.Locality
			}
			if tier != "local" {
				continue
			}
			proposal := domain.IntentModelProposal{Agent: agent, Model: entry.Provider + "/" + entry.ID}
			if requireTools && ModelProposalValidator(catalog, store)(ctx, root, proposal) != nil {
				continue
			}
			candidates = append(candidates, entry)
		}
		sort.Slice(candidates, func(i, j int) bool {
			left, right := candidates[i].Provider == assignedProvider, candidates[j].Provider == assignedProvider
			if left != right {
				return left
			}
			return candidates[i].Provider+"/"+candidates[i].ID < candidates[j].Provider+"/"+candidates[j].ID
		})
		if len(candidates) == 0 {
			return errors.New("fallback: no eligible local model")
		}
		candidate := candidates[0]
		limit, err := budget(candidate.Provider, candidate.ID)
		if err != nil || limit <= 0 {
			return errors.New("fallback: local context budget unavailable")
		}
		var bound providers.Provider
		var boundToken string
		admit := func(action func(providers.Provider, string) error) error {
			return store.WithResolvedProvider(ctx, candidate.Provider, func(p providers.Provider, token string) error {
				if providers.Fingerprint(p) != candidate.ProviderFingerprint || (expectedFingerprint != "" && providers.RoutingFingerprint(p) != expectedFingerprint) {
					return errors.New("fallback: provider changed")
				}
				return catalog.WithSnapshot(func(snapshot providers.CatalogSnapshot) error {
					found := false
					for _, entry := range snapshot.Models {
						if entry.Provider != candidate.Provider || entry.ID != candidate.ID || entry.ProviderFingerprint != providers.Fingerprint(p) || entry.ContextWindow != candidate.ContextWindow || (requireTools && (!entry.ToolsKnown || !entry.SupportsTools)) {
							continue
						}
						tier := entry.Tier
						if tier != "local" && tier != "cloud" {
							tier = p.Locality
						}
						found = tier == "local"
					}
					if !found {
						return errors.New("fallback: model capability or locality changed")
					}
					if err := ctx.Err(); err != nil {
						return err
					}
					return action(p, token)
				})
			})
		}
		err = admit(func(p providers.Provider, token string) error { bound, boundToken = p, token; return nil })
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := invoke(bound, candidate.ID, boundToken, limit); err != nil {
			return err
		}
		return admit(func(p providers.Provider, token string) error {
			if providers.RoutingFingerprint(p) != providers.RoutingFingerprint(bound) || token != boundToken {
				return errors.New("fallback: model binding changed")
			}
			return nil
		})
	}
}
