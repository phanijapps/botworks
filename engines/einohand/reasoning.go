package einohand

import (
	"context"
	"log"
	"slices"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
)

// agentReasoningContext applies a pinned agent's effort only when the
// conversation has no explicit choice for the model being dispatched.
func (e *Engine) agentReasoningContext(ctx context.Context, pinned *registry.AgentSpec, prov providers.Provider, model string) context.Context {
	if pinned == nil || pinned.Model != prov.Name+"/"+model || pinned.ReasoningEffort == "" || providers.HasReasoningOverride(ctx, prov, model) {
		return ctx
	}
	if e.deps.ModelCatalog != nil {
		m := e.deps.ModelCatalog.ModelOrID(prov.Name, model)
		if !slices.Contains(m.ReasoningEfforts(prov), pinned.ReasoningEffort) {
			log.Printf("einohand: agent %s reasoning effort %q unavailable for %s/%s; using provider default", pinned.Name, pinned.ReasoningEffort, prov.Name, model)
			return ctx
		}
	}
	return providers.WithReasoningEffort(ctx, prov, model, pinned.ReasoningEffort)
}
