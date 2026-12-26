package server

import (
	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func tokenCount(total store.ChatTotals, counter domain.Counter) apigen.ChatTokenCount {
	// Exact integers are required at the browser boundary, even when
	// individually representable reports accumulate across many turns.
	if counter.Value < 0 || counter.Value > 1<<53-1 {
		return apigen.ChatTokenCount{Status: apigen.ChatTokenCountStatusUnavailable}
	}
	status := apigen.ChatTokenCountStatusKnown
	if total.Legacy || counter.Reports < uint64(total.Requests) {
		if counter.Reports == 0 {
			return apigen.ChatTokenCount{Status: apigen.ChatTokenCountStatusUnavailable}
		}
		status = apigen.ChatTokenCountStatusPartial
	}
	return apigen.ChatTokenCount{Status: status, Value: &counter.Value}
}

func chatTotalsView(total store.ChatTotals) apigen.ChatUsageTotals {
	input := tokenCount(total, total.Usage.Input)
	cached := tokenCount(total, total.Usage.Cached)
	uncached := apigen.ChatTokenCount{Status: apigen.ChatTokenCountStatusUnavailable}
	if input.Status == apigen.ChatTokenCountStatusKnown && cached.Status == apigen.ChatTokenCountStatusKnown && *cached.Value <= *input.Value {
		value := *input.Value - *cached.Value
		uncached = apigen.ChatTokenCount{Status: apigen.ChatTokenCountStatusKnown, Value: &value}
	}
	return apigen.ChatUsageTotals{Input: input, Cached: cached, Uncached: uncached, Output: tokenCount(total, total.Usage.Output)}
}

func chatUsageView(usage *store.ChatUsage) *apigen.ChatUsage {
	if usage == nil {
		return nil
	}
	view := &apigen.ChatUsage{CurrentConversation: chatTotalsView(usage.Current), HistoricalUsage: chatTotalsView(usage.Historical)}
	if last := usage.Last; last != nil {
		view.LastResponse = &apigen.ChatResponseUsage{Usage: chatTotalsView(last.ChatTotals), DurationMs: last.DurationMS, ProviderRequests: last.Requests, ToolCount: last.Tools}
	}
	return view
}
