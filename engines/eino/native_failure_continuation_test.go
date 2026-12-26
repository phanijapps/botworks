package eino

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// A child whose native fetch failed (HTTP 403, a fixed non-source result)
// must not make the session unresumable; the continuation used to refuse with
// "earlier native research lacks source authorization provenance".
func TestFailedChildNativeFetchDoesNotBlockContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "forbidden", http.StatusForbidden)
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
				"continue":    {{content: "continued"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "failed-native-" + loop
			configureNativeWard(t, a, newWardVault(t), sid)
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 1}
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1", Budget: budget}))
			if !completed(first) {
				t.Fatalf("first run failed: %+v", first)
			}
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			for _, ev := range second {
				if strings.Contains(ev.Text, "lacks source authorization provenance") {
					t.Fatalf("a failed fetch blocked the continuation: %s", ev.Text)
				}
			}
			if !completed(second) {
				t.Fatalf("continuation failed: %+v", second)
			}
		})
	}
}
