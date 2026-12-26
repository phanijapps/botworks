package eino

import (
	"encoding/json"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestDelegationRequiredToolOutcomes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, expected, loop string
		required, hosted     bool
		allow                []string
		steps                []fakeGenStep
		childCalls           int
	}{
		{"blocked empty", "BLOCKED", LoopADK, true, false, []string{}, nil, 0},
		{"blocked unknown", "BLOCKED", LoopLegacy, true, false, []string{"not-installed"}, nil, 0},
		{"blocked unmounted ward", "BLOCKED", LoopADK, true, false, []string{"shell"}, nil, 0},
		{"prose after nudge", "UNVERIFIED", LoopADK, true, false, nil, []fakeGenStep{{content: "I checked"}, {content: "Still only prose"}}, 2},
		{"writer", "SUCCEEDED", LoopADK, false, false, []string{}, []fakeGenStep{{content: "Draft done"}}, 1},
		{"CLI success", "SUCCEEDED", LoopADK, true, true, []string{"shell"}, []fakeGenStep{{toolCall: "shell", args: `{"command":"printf evidence"}`}, {content: "checked"}}, 2},
		{"CLI failed", "UNVERIFIED", LoopLegacy, true, true, []string{"shell"}, []fakeGenStep{{toolCall: "shell", args: `{"command":"exit 1"}`}, {content: "draft"}}, 2},
		{"tool error", "UNVERIFIED", LoopADK, true, true, []string{"shell"}, []fakeGenStep{{toolCall: "shell", args: `{}`}, {content: "draft"}}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := agentSnap()
			child := snap.Agents["researcher"]
			child.Tools, child.RequireToolUse = tc.allow, tc.required
			snap.Agents["researcher"] = child
			call, args := "delegate_researcher", `{"task":"child-task evidence"}`
			if tc.loop == LoopLegacy {
				call, args = "delegate_agent", `{"agent":"researcher","task":"child-task evidence"}`
			}
			gen := &toolsGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"evidence": {{toolCall: call, args: args}, {content: "parent done"}}, "child-task": tc.steps,
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(tc.loop); err != nil {
				t.Fatal(err)
			}
			vault := newWardVault(t)
			a.SetWardProvider(vault)
			if tc.hosted {
				if err := a.EnsureWard(t.Context(), "evidence", "stock-analysis"); err != nil {
					t.Fatal(err)
				}
			}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "evidence", Goal: "evidence goal", Model: "prov/m1"}))
			if got := len(gen.tools) - 2; got != tc.childCalls {
				t.Fatalf("child called model %d times; want %d", got, tc.childCalls)
			}
			rows, err := a.st.Replay("evidence", 0, 50)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Role != "tool" || row.ToolName != call {
					continue
				}
				view, found, err := a.st.DelegationView(row.ID)
				var h domain.DelegationHandoff
				if !found || err != nil || json.Unmarshal([]byte(view), &h) != nil || h.Outcome != tc.expected {
					t.Fatalf("expected %s, got %q (found %t, err %v)", tc.expected, view, found, err)
				}
				if (h.Model == nil) != (tc.childCalls == 0) {
					t.Fatalf("unexpected observed model for %d child calls: %v", tc.childCalls, h.Model)
				}
				return
			}
			t.Fatal("no delegation result in transcript")
		})
	}
}
