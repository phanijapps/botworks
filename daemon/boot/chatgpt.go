package boot

import (
	"context"

	"zbot/daemon/server"
	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/modelaccounts/oauth"
	accountruntime "zbot/engine/einohand/lib/modelaccounts/runtime"
	"zbot/engine/einohand/lib/providers"
)

func wireChatGPT(ctx context.Context, accounts *modelaccounts.Store, store *providers.Store, catalog *providers.Catalog, srv *server.Server) *oauth.Service {
	broker := accountruntime.New(accounts)
	broker.SetCatalog(catalog)
	authorization := oauth.New(ctx, accounts, store, productName)
	authorization.SetPublicationHooks(broker.BeginReauthorization)
	store.AccountProviders(broker.Providers)
	srv.SetChatGPTRuntime(broker, authorization)
	return authorization
}
