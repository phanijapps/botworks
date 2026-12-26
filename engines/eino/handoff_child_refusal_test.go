package eino

import (
	"regexp"
	"strings"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestChildBuiltinRefusalKeepsCompleteHandoff(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, phase := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			t.Run(loop+"/"+string(phase), func(t *testing.T) {
				name, args := "delegate_researcher", `{"task":"child-task"}`
				if loop == LoopLegacy {
					name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
				}
				snap := agentSnap()
				researcher := snap.Agents["researcher"]
				researcher.Tools = []string{"echo"}
				snap.Agents["researcher"] = researcher
				snap.Hooks = map[string]registry.HookSpec{"deny-echo": {Event: phase, Matcher: regexp.MustCompile(`^echo$`), Command: "exit 2", Path: t.TempDir() + "/hook.yaml"}}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"root-task":  {{toolCall: name, args: args}, {content: "done"}},
					"child-task": {{toolCall: "echo", args: `{"text":"PRIVATE-DENIED-RESULT"}`}, {content: strings.Repeat("evidence ", 1000) + "CHILD-REFUSAL-TAIL"}},
				}}}
				a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
				a.SetHookRunner(&hooks.Runner{Snapshot: func() registry.Snapshot { return snap }})
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snap) })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "child-refusal-full-" + loop, Goal: "root-task", Model: "prov/m1"}))
				gen.mu.Lock()
				defer gen.mu.Unlock()
				for _, call := range gen.calls {
					for _, msg := range call {
						if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "CHILD-REFUSAL-TAIL") {
							if strings.Contains(msg.Content, "PRIVATE-DENIED-RESULT") {
								t.Fatal("denied tool output reached parent")
							}
							return
						}
					}
				}
				var texts []string
				for _, event := range events {
					if event.Text != "" {
						texts = append(texts, event.Text)
					}
				}
				t.Fatalf("complete child handoff unavailable: %v", texts)
			})
		}
	}
}
