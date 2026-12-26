package eino

import (
	"fmt"
	"sort"
	"testing"
	"time"

	"zbot/zh/domain"
)

// Keep the timing comparison isolated from unrelated parallel fixtures.
func TestParallelMakespanAgainstSerialBaseline(t *testing.T) {
	// maxConcurrent is the most children in flight at once, from the
	// generator's recorded call intervals. It is the structural fact the
	// wall-clock ratio only approximates, and it does not depend on load.
	maxConcurrent := func(intervals [][2]time.Time) int {
		var points [][2]int
		for _, iv := range intervals {
			points = append(points, [2]int{int(iv[0].UnixNano()), 1}, [2]int{int(iv[1].UnixNano()), -1})
		}
		sort.Slice(points, func(i, j int) bool {
			if points[i][0] != points[j][0] {
				return points[i][0] < points[j][0]
			}
			return points[i][1] > points[j][1]
		})
		live, peak := 0, 0
		for _, pt := range points {
			live += pt[1]
			if live > peak {
				peak = live
			}
		}
		return peak
	}
	run := func(limit int) (time.Duration, int) {
		t.Helper()
		g := &baselineGenerator{delay: 120 * time.Millisecond, routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
			"baseline root": {{toolCall: "delegate_researcher", args: `{"task":"baseline child one"}`, extra: []fakeGenStep{
				{toolCall: "delegate_researcher", args: `{"task":"baseline child two"}`},
				{toolCall: "delegate_researcher", args: `{"task":"baseline child three"}`},
			}}, {content: "done"}}, "baseline child": {{content: "fixture finding"}},
		}}}
		a := newADKDelegating(t, g, agentSnap)
		a.SetParallelLimit(limit)
		start := time.Now()
		ids := map[string]bool{}
		var tokensIn, tokensOut int64
		var first time.Duration
		for event := range mustRun(t, a, domain.GoalRequest{SessionID: fmt.Sprintf("measure-%d", limit), Goal: "baseline root", Model: "prov/m1"}) {
			if event.Kind == domain.EventDelegationCompleted && event.Delegation != nil {
				if event.Delegation.Handoff == nil || event.Delegation.Handoff.Outcome != "SUCCEEDED" {
					t.Fatalf("lost child handoff: %+v", event.Delegation)
				}
				ids[event.Delegation.CallID] = true
				if first == 0 {
					first = time.Since(start)
				}
				tokensIn += event.Delegation.TokensIn
				tokensOut += event.Delegation.TokensOut
			}
		}
		elapsed := time.Since(start)
		if len(ids) != 3 || ids[""] || tokensIn != 300 || tokensOut != 30 {
			t.Fatalf("lost attribution or evidence: %v %d/%d", ids, tokensIn, tokensOut)
		}
		t.Logf("limit=%d wall=%s first_child=%s child_calls=%d input_tokens=%d output_tokens=%d accepted_handoffs=%d/3", limit, elapsed, first, len(g.intervals), tokensIn, tokensOut, len(ids))
		g.mu.Lock()
		overlap := maxConcurrent(g.intervals)
		g.mu.Unlock()
		return elapsed, overlap
	}
	serialTime, serialOverlap := run(1)
	parallelTime, parallelOverlap := run(3)
	t.Logf("serial=%s overlap=%d | parallel=%s overlap=%d ratio=%.3f", serialTime, serialOverlap, parallelTime, parallelOverlap, float64(parallelTime)/float64(serialTime))
	if serialOverlap != 1 {
		t.Fatalf("limit 1 must run children one at a time; %d overlapped", serialOverlap)
	}
	if parallelOverlap < 2 {
		t.Fatalf("limit 3 must overlap children; at most %d in flight", parallelOverlap)
	}
}
