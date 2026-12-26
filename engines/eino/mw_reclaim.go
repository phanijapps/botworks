package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/compaction"
	"zbot/zh/domain"
)

// reclaimMW is the ONE per-request context pass. It runs after budgetMW has
// refreshed the tool inventory and inserted the transient nudge, and before
// usageMW's send guard, so it measures the exact composed payload the guard
// will: final state.ToolInfos, injected context, nudge in place.
//
// If the composed request is over the compaction target, make one bounded
// summary attempt through the kernel policy and re-measure. The guard is
// the final word — this pass never sends or clears exact tool evidence.
//
// Replaces compactionMW. Like it, raises PreCompact through the hook runner
// so the decision is on the Timeline with run attribution.
type reclaimMW struct {
	adk.BaseChatModelAgentMiddleware
	a       *Adapter
	ctx     context.Context
	events  chan domain.TimelineEvent
	in      runInput
	emit    emitFunc
	ids     *messageIDs
	comp    domain.Compactor
	target  int // compaction target in the guard's units (0 = disabled)
	limit   int // hard input limit in the guard's units (0 = none)
	summary int // max output tokens for one summary attempt
}

// composedEstimate serializes the request the way the guard does, from the
// state the middleware sees, and returns the guard's token estimate. Tools
// come from state.ToolInfos (the inventory budgetMW just refreshed).
func composedEstimate(state *adk.ChatModelAgentState) (int, error) {
	shapes := make([]schema.Message, len(state.Messages))
	for i, m := range state.Messages {
		if m != nil {
			shapes[i] = *m
			shapes[i].ResponseMeta = nil
		}
	}
	body, err := json.Marshal(struct {
		Messages      []schema.Message   `json:"messages"`
		Tools         []*schema.ToolInfo `json:"tools,omitempty"`
		DeferredTools []*schema.ToolInfo `json:"deferred_tools,omitempty"`
	}{shapes, state.ToolInfos, nil})
	if err != nil {
		return 0, fmt.Errorf("reclaim: estimate")
	}
	// Mirrors compaction.CheckRequest's arithmetic without its limit check.
	return (len(body)+2)/3 + 32, nil
}

// BeforeModelRewriteState runs the reclaim pass and then, on EVERY path,
// emits one start-of-turn line carrying the context the provider is about
// to receive and the budget it must fit — the data the UI's context meter
// and the "thinking" live state read. Nothing else streams mid-turn today
// (the model is called with Generate), so this line is what makes a long
// turn read as live rather than stalled.
func (m *reclaimMW) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, mc *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	ctx, state, err := m.reclaim(ctx, state, mc)
	if err == nil && state != nil {
		if est, eerr := composedEstimate(state); eerr == nil {
			line := fmt.Sprintf("engine: thinking · context %d est", est)
			if m.limit > 0 {
				line += fmt.Sprintf(" · budget %d", m.limit)
			}
			m.emit(domain.EventAgentStep, line)
			if fixed, protected, err := contextContributions(state, m.ids); err == nil {
				m.emit(domain.EventAgentStep, fmt.Sprintf("engine: context composition · fixed %d est · protected %d est (overlapping)", fixed, protected))
			}
		}
	}
	return ctx, state, err
}

func (m *reclaimMW) reclaim(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if m.comp == nil || len(state.Messages) == 0 || m.target <= 0 {
		return ctx, state, nil
	}
	est, err := composedEstimate(state)
	if err != nil {
		return ctx, state, nil
	}
	// Reclaim when over the target, OR over a known limit even if a
	// configuration set the target above it (the guard would reject).
	if est <= m.target && (m.limit <= 0 || est <= m.limit) {
		return ctx, state, nil
	}
	if m.in.historyPolicy.hasFullHandoffs() || containsDelegationResult(state.Messages) {
		m.emit(domain.EventAgentStep, "engine: reclaim skipped to retain complete delegated evidence; use a larger context or narrower task if it does not fit")
		return ctx, state, nil
	}
	// Over target. Reclaim runs at most once per model call.
	ev := domain.HookEvent{Event: domain.HookPreCompact, SessionID: m.in.sessionID, Payload: map[string]any{"estimate": est, "target": m.target}}
	if d := m.a.runHook(ctx, m.events, m.in, ev); d.Action == domain.HookBlock {
		m.emit(domain.EventAgentStep, "engine: reclaim blocked by a PreCompact hook — "+d.Reason)
		return ctx, state, nil
	}
	dm := toDomainMessages(state.Messages, m.ids)
	out, stats, err := m.compactCapped(ctx, dm)
	adopted := stats.Strategy == "summarize" || stats.Strategy == "summarize-uncapped"
	if err != nil || !adopted || len(out) != len(dm)-stats.MessagesBefore+stats.MessagesAfter {
		if err != nil {
			m.emit(domain.EventAgentStep, "engine: reclaim skipped: "+err.Error())
		}
		return ctx, state, nil
	}
	// Rebuild on a COPY first: the working state is replaced only if the
	// rebuilt composed request fits the limit (or there is no limit). An
	// over-limit candidate is discarded whole and the original history
	// stands, so a rejected reclaim never loses what it tried to shrink.
	prefix, tail := splitShape(state.Messages, out)
	if tail < 0 {
		m.emit(domain.EventAgentStep, "engine: reclaim skipped: unexpected policy shape")
		return ctx, state, nil
	}
	fresh := make([]*schema.Message, 0, prefix+1+tail)
	fresh = append(fresh, state.Messages[:prefix]...)
	// The summary is an assistant-role historical block, never system and
	// never user: it cannot be read as an instruction or impersonate the
	// user, and it sits between complete exchanges so no tool pair is split.
	fresh = append(fresh, schema.AssistantMessage(compaction.SummaryHeader+strings.TrimSpace(strings.TrimPrefix(out[prefix].Content, compaction.SummaryHeader)), nil))
	fresh = append(fresh, state.Messages[len(state.Messages)-tail:]...)
	candidate := *state
	candidate.Messages = fresh
	after, err := composedEstimate(&candidate)
	if err != nil {
		return ctx, state, nil
	}
	if m.limit > 0 && after > m.limit {
		m.emit(domain.EventAgentStep, fmt.Sprintf("engine: reclaim candidate %d still over limit %d; history left unchanged (%d -> %d est)", after, m.limit, est, after))
		return ctx, state, nil
	}
	state.Messages = fresh
	m.a.emitCompaction(m.ctx, m.events, m.in, &stats)
	m.emit(domain.EventAgentStep, fmt.Sprintf("engine: reclaim %d -> %d est (target %d, limit %d)", est, after, m.target, m.limit))
	return ctx, state, nil
}

func (m *reclaimMW) compactCapped(ctx context.Context, dm []domain.Message) ([]domain.Message, domain.CompactionStats, error) {
	if c, ok := m.comp.(cappedCompactor); ok {
		return c.CompactCapped(ctx, dm, domain.TokenBudget{MaxTotalTokens: m.target}, m.summary)
	}
	// A policy without the capped contract cannot guarantee the adoption
	// gates (cap, stop reason, protected spans, shrink). Decline rather
	// than adopt an unverified summary; the guard then reports overflow.
	return dm, domain.CompactionStats{Strategy: "none"}, compaction.ErrSummaryRejected
}

type cappedCompactor interface {
	CompactCapped(ctx context.Context, messages []domain.Message, budget domain.TokenBudget, maxTokens int) ([]domain.Message, domain.CompactionStats, error)
}

// splitShape recovers (prefix, tail) from the policy's output by matching
// its verbatim prefix and suffix against the structured originals.
func splitShape(orig []*schema.Message, out []domain.Message) (prefix, tail int) {
	if len(out) == 0 || len(orig) == 0 {
		return 0, -1
	}
	prefix = 0
	for prefix < len(orig) && prefix < len(out) && out[prefix].Role == domain.RoleSystem && !strings.HasPrefix(out[prefix].Content, compaction.SummaryHeader) {
		prefix++
	}
	if prefix < len(orig) && orig[prefix].Role == schema.User && prefix < len(out) && out[prefix].Role == domain.RoleUser {
		prefix++
	}
	tail = len(out) - prefix - 1
	if tail < 0 || tail > len(orig)-prefix {
		return prefix, -1
	}
	return prefix, tail
}
