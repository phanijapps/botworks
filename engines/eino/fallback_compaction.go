package eino

import (
	"context"

	"zbot/shard/engine/compaction"
	"zbot/zh/domain"
)

// fallbackAwareCompactor stops the original cloud summarizer after a child
// switches to a local model. The existing overflow guard then fails safely.
type fallbackAwareCompactor struct {
	in    runInput
	inner domain.Compactor
}

func (c *fallbackAwareCompactor) allowed() bool {
	_, _, source, _ := c.in.selectedModel()
	return source != "fallback"
}
func (c *fallbackAwareCompactor) ShouldCompact(ctx context.Context, state domain.ContextState) bool {
	return c.allowed() && c.inner.ShouldCompact(ctx, state)
}
func (c *fallbackAwareCompactor) Compact(ctx context.Context, messages []domain.Message, budget domain.TokenBudget) ([]domain.Message, domain.CompactionStats, error) {
	if !c.allowed() {
		return messages, domain.CompactionStats{Strategy: "none"}, compaction.ErrSummaryRejected
	}
	return c.inner.Compact(ctx, messages, budget)
}
func (c *fallbackAwareCompactor) CompactCapped(ctx context.Context, messages []domain.Message, budget domain.TokenBudget, maxTokens int) ([]domain.Message, domain.CompactionStats, error) {
	inner, ok := c.inner.(cappedCompactor)
	if !c.allowed() || !ok {
		return messages, domain.CompactionStats{Strategy: "none"}, compaction.ErrSummaryRejected
	}
	return inner.CompactCapped(ctx, messages, budget, maxTokens)
}
