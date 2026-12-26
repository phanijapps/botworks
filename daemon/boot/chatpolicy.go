package boot

// The chat plane's context policy (39): the same clearing the engine
// applies — one policy for both planes, the same registry (`compaction.
// freehand_models` included). The budget is the kit's (the one
// resolution chain), read per send; a model whose ceiling cannot be
// resolved clears nothing (the chat plane has no guard to refuse).

import (
	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/compaction"
)

func wireChatContextPolicy(chatSvc *chat.Service, kit *engineKit, policyFor func(provider, model string) compaction.ContextPolicy) {
	chatSvc.SetContextPolicy(chat.ClearingPolicy(policyFor))
	chatSvc.SetInputBudget(func(providerName, model string) int {
		if kit == nil || kit.budget == nil {
			return 0
		}
		n, err := kit.budget(providerName, model)
		if err != nil || n <= 0 {
			return 0
		}
		return n
	})
}
