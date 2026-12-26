package chat

import (
	"context"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// ProviderStore is the subset of the providers Store the chat needs
// (atomic provider+credential resolution — the same seam discovery uses).
type ProviderStore interface {
	Lookup(name string) (providers.Provider, error)
	ResolvedLookup(ctx context.Context, name string) (providers.Provider, string, error)
	Secrets() providers.SecretStore
}

// NewStoreBacked wires the chat over the providers store's atomic
// lookup+credential seam, avoiding the update-race where a provider's
// new key could be sent to its old URL.
func NewStoreBacked(db *store.Store, provStore ProviderStore, completer Completer, toolProv domain.Provider, bus *eventbus.Bus, idGen func() string) *Service {
	svc := New(db,
		provStore.Lookup,
		func(ctx context.Context, p providers.Provider) (string, error) {
			return providers.ResolveCredential(ctx, p, provStore.Secrets())
		},
		completer, toolProv, bus, idGen)
	return svc
}
