package modelrouting

import (
	"errors"
	"fmt"

	"zbot/engine/einohand/lib/providers"
)

// ErrInvalidInputBudget marks a known window that cannot fit its reserve.
var ErrInvalidInputBudget = errors.New("invalid model input budget")

// ModelInputBudget resolves a model's INPUT budget through the single chain
// in providers.Resolve: window from (1) the operator's model_limits.yaml,
// (2) the provider's own report, (3) the cited built-in table, (4) the
// 128K default; minus the output reserve — the entry's if it declares one,
// else the 64K default. config.yaml no longer carries token ceilings; the
// file is the only place a per-model number lives.
//
// A window too small to fit the reserve plus a real request is a
// configuration error: it fails the run up front, naming the model, the
// window and the reserve — never a silent clamp to 1 (the "limit 1" bug).
// ModelInputBudget: see the comment below and the package doc.
func ModelInputBudget(store *providers.Store, catalog *providers.Catalog) InputBudget {
	return func(provider, model string) (int, error) {
		window, reserve, src := providers.Resolve(catalog.ModelOrID(provider, model), store.Limits())
		if reserve == 0 {
			reserve = providers.DefaultReserveTokens
		}
		budget := window - reserve
		if budget < providers.MinInputTokens {
			return 0, fmt.Errorf("model %s/%s: context window %d (%s) minus output reserve %d leaves %d input tokens, below the %d floor; fix model_limits.yaml or the reserve: %w",
				provider, model, window, src, reserve, budget, providers.MinInputTokens, ErrInvalidInputBudget)
		}
		return budget, nil
	}
}
