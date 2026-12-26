package eino

import (
	"context"
	"testing"

	"zbot/shard/engine/providers"
	"zbot/zh/domain"
)

type countingFallbackCompactor struct{ calls int }

func (c *countingFallbackCompactor) ShouldCompact(context.Context, domain.ContextState) bool {
	return true
}
func (c *countingFallbackCompactor) Compact(_ context.Context, m []domain.Message, _ domain.TokenBudget) ([]domain.Message, domain.CompactionStats, error) {
	c.calls++
	return m, domain.CompactionStats{}, nil
}
func (c *countingFallbackCompactor) CompactCapped(_ context.Context, m []domain.Message, _ domain.TokenBudget, _ int) ([]domain.Message, domain.CompactionStats, error) {
	c.calls++
	return m, domain.CompactionStats{}, nil
}

func TestFallbackNeverSendsLocalContextToCloudCompactor(t *testing.T) {
	choice := &modelSelection{provider: "cloud", model: "m", source: "intent"}
	inner := &countingFallbackCompactor{}
	a := &Adapter{depthCap: 1, compactorFor: func(string, string) domain.Compactor { return inner }, localModelFallback: func(context.Context, string, string, string, string, string, bool, func(providers.Provider, string, string, int) error) error {
		return nil
	}}
	in := runInput{selection: choice, isChild: true, depth: 1, modelSource: "intent", assignedTier: "cloud", chargeReview: func() bool { return true }}
	guard := a.compactorForRun(in)
	choice.set("local", "m", "fallback", "local")
	messages := []domain.Message{{Role: domain.RoleTool, Content: "PRIVATE_LOCAL_SENTINEL"}}
	if guard.ShouldCompact(t.Context(), domain.ContextState{}) {
		t.Fatal("local context offered to cloud compactor")
	}
	capped, ok := guard.(cappedCompactor)
	if !ok {
		t.Fatal("fallback compactor lost capped contract")
	}
	if _, _, err := capped.CompactCapped(t.Context(), messages, domain.TokenBudget{}, 100); err == nil || inner.calls != 0 {
		t.Fatal("local context sent to cloud compactor")
	}
}
