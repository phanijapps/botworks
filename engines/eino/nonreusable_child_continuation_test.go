package eino

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// A finished research session is meant to be followed up. A child's fetch
// from a site that forbids reuse (Cache-Control: no-store) stays in the
// history the follow-up is shown -- labelled historical and unverified -- and
// is never fetched again; the follow-up must not be refused.
func TestNonReusableChildFetchDoesNotBlockFollowUp(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write([]byte("non-reusable ward evidence"))
			}))
			t.Cleanup(server.Close)
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
			snap.Agents["researcher"] = spec
			call := fakeGenStep{toolCall: "delegate_researcher", args: `{"task":"fetch child"}`}
			if loop == LoopLegacy {
				call = fakeGenStep{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"fetch child"}`}
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal": {call, {content: "first answer"}},
				"fetch child": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "child done"}},
				"continue":    {{content: "follow-up done"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "no-store-child-" + loop
			configureNativeWard(t, a, newWardVault(t), sid)
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 1}
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1", Budget: budget}))
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			if !completed(first) || !completed(second) || requests.Load() != 1 {
				t.Fatalf("follow-up refused or source fetched again: requests=%d first=%+v second=%+v", requests.Load(), first, second)
			}
			for _, ev := range second {
				if strings.Contains(ev.Text, "does not permit reuse") {
					t.Fatalf("a non-reusable source blocked the follow-up: %s", ev.Text)
				}
			}
		})
	}
}
