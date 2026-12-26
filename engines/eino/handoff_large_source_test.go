package eino

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestParentReceivesLargeAuthorizedNativeSource(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			large := strings.Repeat("source evidence ", 17000) + "END-OF-SOURCE"
			if len(large) <= 256*1024 {
				t.Fatal("source must exceed the old capture limit")
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				_, _ = w.Write([]byte(large))
			}))
			t.Cleanup(server.Close)
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = dispatchDelegateTool, `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "parent done"}},
				"child source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "child write-up"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snap) })
			a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 1000000 })})
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "large-native-" + loop, Goal: "parent goal", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			gen.mu.Lock()
			defer gen.mu.Unlock()
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == delegate && strings.Contains(msg.Content, large) && strings.Contains(msg.Content, "child write-up") {
						return
					}
				}
			}
			t.Fatalf("parent did not receive the complete native source; event count %d", len(events))
		})
	}
}
