package eino

import (
	"regexp"
	"strings"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// A hook that reviewed the child response has not yet reviewed its source
// evidence. Do not let the parent proceed on only the compact receipt.
func TestMatchingHandoffHookWithoutEvidenceReviewStopsParent(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			name, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			snapshot := func() registry.Snapshot {
				snap := agentSnap()
				researcher := snap.Agents["researcher"]
				researcher.Tools = []string{"echo"}
				snap.Agents["researcher"] = researcher
				snap.Hooks = map[string]registry.HookSpec{"review": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^delegate_`), Command: "exit 0", Path: t.TempDir() + "/hook.yaml"}}
				return snap
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"root-task":  {{toolCall: name, args: args}, {content: "unexpected parent"}},
				"child-task": {{toolCall: "echo", args: `{"text":"source evidence"}`}, {content: "approved child answer"}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			a.SetHookRunner(&hooks.Runner{Snapshot: snapshot})
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "incomplete-hook-" + loop, Goal: "root-task", Model: "prov/m1"}))
			gen.mu.Lock()
			rootCalls := 0
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == "user" && msg.Content == "root-task" {
						rootCalls++
						break
					}
				}
			}
			gen.mu.Unlock()
			if rootCalls != 1 {
				t.Fatalf("parent calls = %d; want 1", rootCalls)
			}
			for _, event := range events {
				if strings.Contains(event.Text, "evidence could not be verified against hook policy") {
					return
				}
			}
			t.Fatal("missing incomplete hook review explanation")
		})
	}
}
