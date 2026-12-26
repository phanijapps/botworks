package server

import (
	"testing"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestChatUsageAggregatePrecision(t *testing.T) {
	totals := store.ChatTotals{Requests: 2, Usage: domain.Usage{Input: domain.Counter{Value: 1<<53 + 1, Reports: 2}, Cached: domain.Counter{Reports: 2}}}
	view := chatTotalsView(totals)
	if view.Input.Status != "unavailable" || view.Input.Value != nil || view.Uncached.Value != nil {
		t.Fatal(view)
	}
}

func TestChatUsageCoverage(t *testing.T) {
	totals := store.ChatTotals{Requests: 2, Usage: domain.Usage{Input: domain.Counter{Value: 100, Reports: 2}, Output: domain.Count(5, true)}}
	v := chatTotalsView(totals)
	if v.Input.Status != "known" || v.Output.Status != "partial" || v.Cached.Value != nil || v.Uncached.Value != nil {
		t.Fatal(v)
	}
	totals.Usage.Cached = domain.Counter{Reports: 2}
	v = chatTotalsView(totals)
	if v.Cached.Value == nil || *v.Cached.Value != 0 || v.Uncached.Value == nil || *v.Uncached.Value != 100 {
		t.Fatal(v)
	}
	totals.Usage.Cached = domain.Count(40, true)
	v = chatTotalsView(totals)
	if v.Cached.Status != "partial" || v.Uncached.Value != nil {
		t.Fatal(v)
	}
	totals.Usage.Cached = domain.Counter{Reports: 2, Value: 120}
	if chatTotalsView(totals).Uncached.Value != nil {
		t.Fatal("negative uncached usage")
	}
}
