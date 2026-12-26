package eino

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// Karta touches last_used in the ward's .zbot/config.yaml on every ward
// entry, and that file is part of the ward policy digest. A follow-up of a
// ward research session therefore always sees a "changed" policy and used to
// be refused. Policy changes apply at the admission boundary; they do not
// stop the follow-up.
func TestWardPolicyTouchDoesNotBlockFollowUp(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("ward source evidence"))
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
			vault := newWardVault(t)
			sid := "ward-touch-" + loop
			configureNativeWard(t, a, vault, sid)
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 1}
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1", Budget: budget}))
			if !completed(first) {
				t.Fatalf("first run failed: %+v", first)
			}
			// What Karta does on ward entry: touch last_used in the hashed file.
			config := filepath.Join(vault.Root(), "stock-analysis", ".zbot", "config.yaml")
			before, err := os.ReadFile(config)
			if err != nil {
				t.Fatal(err)
			}
			touched := regexp.MustCompile(`(?m)^(last_used:\s*)\S+`).ReplaceAllString(string(before), "${1}2026-12-04T16:44:14Z")
			if touched == string(before) {
				t.Fatal("fixture has no last_used to touch")
			}
			if err := os.WriteFile(config, []byte(touched), 0o644); err != nil {
				t.Fatal(err)
			}
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			for _, ev := range second {
				if strings.Contains(ev.Text, "policy changed") {
					t.Fatalf("a policy-only touch blocked the follow-up: %s", ev.Text)
				}
			}
			if !completed(second) {
				t.Fatalf("follow-up failed: %+v", second)
			}
		})
	}
}
