package eino

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// A follow-up that delegates again: the NEW child's first model call
// reauthorizes the session's recorded history. The child never delegated, so
// the root's delegation rows must not be judged against the child's depth
// budget (every agent here has MaxDepth 0, as the built-in roster does).
func TestFollowUpDelegationChildReauthorizesInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
			snap.Agents["researcher"] = spec
			// A real source in the first run: on the follow-up the new child's
			// policy restores it, so its first model call runs the full
			// history admission.
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("ward source evidence"))
			}))
			t.Cleanup(server.Close)
			fetch := fakeGenStep{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}
			call := fakeGenStep{toolCall: "delegate_researcher", args: `{"task":"child task"}`}
			if loop == LoopLegacy {
				call = fakeGenStep{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"child task"}`}
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal": {call, {content: "first answer"}},
				"child task":  {fetch, {content: "child done"}},
				"continue":    {call, {content: "follow-up answer"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "followup-delegate-" + loop
			configureNativeWard(t, a, newWardVault(t), sid)
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 1}
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1", Budget: budget}))
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			for _, ev := range second {
				if strings.Contains(ev.Text, "cannot be reauthorized") {
					t.Fatalf("the follow-up's child could not reauthorize: %s", ev.Text)
				}
			}
			if !completed(first) || !completed(second) {
				t.Fatalf("runs failed: first=%+v second=%+v", first, second)
			}
		})
	}
}
