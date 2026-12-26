package einohand

// Context clearing bridged through einohand/compaction (39).

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"

	handcomp "zbot/engine/einohand/compaction"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

const clearedPrefix = handcomp.ClearedPrefix

func (e *Engine) clearContext(ctx context.Context, in driveInput, rc runScope, limit int, msgs []*schema.Message, tools []*schema.ToolInfo) []*schema.Message {
	pol := e.contextPolicyForRun(in.provider.Name, in.req.modelID, in.req.compaction)
	stats, text := handcomp.Clear(pol, limit, msgs, tools)
	if stats == nil {
		return msgs
	}
	e.emitEvent(ctx, rc, domain.EventCompactionTriggered, text,
		&domain.TimelineEvent{Kind: domain.EventCompactionTriggered, Compaction: stats},
		map[string]any{"text": text, "agent": rc.agent, "compaction": stats})
	return msgs
}

// emitContextEstimate reports the prepared request with the same estimate used by the input guard.
func (e *Engine) emitContextEstimate(ctx context.Context, rc runScope, provider, model string, limit int, msgs []*schema.Message, tools []*schema.ToolInfo) {
	text := fmt.Sprintf("engine: thinking · context %d est", compaction.EstimateTokens(requestBytes(msgs, tools)))
	if limit > 0 {
		text += fmt.Sprintf(" · budget %d", limit)
	}
	text += " · model " + provider + "/" + model + providers.ReasoningLabel(ctx, provider, model)
	e.emit(ctx, rc, domain.EventAgentStep, text)
}
