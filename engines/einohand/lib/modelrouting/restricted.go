package modelrouting

import (
	"context"
	"errors"

	"zbot/engine/einohand/lib/providers"
)

// RestrictedModelAdmission snapshots policy briefly before inference and again
// before accepting its result. Model calls never hold global policy locks.
func RestrictedModelAdmission(catalog *providers.Catalog, store *providers.Store) Admission {
	return func(ctx context.Context, expected providers.Provider, model string, allowUnknown bool, invoke func(providers.Provider, string) error) error {
		if catalog == nil || store == nil {
			return errors.New("local-only policy: model admission unavailable")
		}
		admit := func(action func(providers.Provider, string) error) error {
			return store.WithResolvedProvider(ctx, expected.Name, func(p providers.Provider, token string) error {
				if providers.RoutingFingerprint(p) != providers.RoutingFingerprint(expected) {
					return errors.New("local-only policy: provider changed")
				}
				return catalog.WithSnapshot(func(snapshot providers.CatalogSnapshot) error {
					tier := p.Locality
					for _, entry := range snapshot.Models {
						if entry.Provider == p.Name && entry.ID == model && entry.ProviderFingerprint == providers.Fingerprint(p) && (entry.Tier == "local" || entry.Tier == "cloud") {
							tier = entry.Tier
							break
						}
					}
					if tier != "local" && (!allowUnknown || tier == "cloud") {
						return errors.New("local-only policy: model locality changed")
					}
					if err := ctx.Err(); err != nil {
						return err
					}
					return action(p, token)
				})
			})
		}
		var bound providers.Provider
		var boundToken string
		if err := admit(func(p providers.Provider, token string) error { bound, boundToken = p, token; return nil }); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := invoke(bound, boundToken); err != nil {
			return err
		}
		return admit(func(_ providers.Provider, token string) error {
			if token != boundToken {
				return errors.New("local-only policy: credentials changed")
			}
			return nil
		})
	}
}
