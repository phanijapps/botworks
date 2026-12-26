package eino

import (
	"regexp"
	"strings"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestContinuationPreservesHandoffAfterProvenBuiltinRefusal(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, phase := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			for _, mode := range []string{"proven", "receipt removed", "view changed"} {
				t.Run(loop+"/"+string(phase)+"/"+mode, func(t *testing.T) {
					name, args := "delegate_researcher", `{"task":"child-task"}`
					if loop == LoopLegacy {
						name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
					}
					snap := agentSnap()
					snap.Hooks = map[string]registry.HookSpec{"deny-echo": {Event: phase, Matcher: regexp.MustCompile(`^echo$`), Command: "exit 2", Path: t.TempDir() + "/hook.yaml"}}
					gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
						"first-task": {{toolCall: "echo", args: `{"text":"should-not-run"}`}, {content: "first answer"}, {toolCall: name, args: args}, {content: "done"}},
						"child-task": {{content: strings.Repeat("evidence ", 1000) + "FULL-AFTER-REFUSAL"}},
					}}}
					a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
					a.SetHookRunner(&hooks.Runner{Snapshot: func() registry.Snapshot { return snap }})
					a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
					a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snap) })
					if err := a.SetLoop(loop); err != nil {
						t.Fatal(err)
					}
					sid := "prior-refusal-" + loop
					drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first-task", Model: "prov/m1"}))
					if mode == "receipt removed" {
						if _, err := a.st.DB().Exec(`DELETE FROM control_root_refusals_v1 WHERE session_id=?`, sid); err != nil {
							t.Fatal(err)
						}
					}
					if mode == "view changed" {
						if _, err := a.st.DB().Exec(`UPDATE delegation_result_views SET view='changed' WHERE message_id IN (SELECT message_id FROM control_root_refusals_v1 WHERE session_id=?)`, sid); err != nil {
							t.Fatal(err)
						}
					}
					gen.mu.Lock()
					before := len(gen.calls)
					gen.mu.Unlock()
					events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
					gen.mu.Lock()
					defer gen.mu.Unlock()
					found, childCalled := false, false
					for _, call := range gen.calls[before:] {
						for _, msg := range call {
							if msg.Role == "user" && msg.Content == "child-task" {
								childCalled = true
							}
							if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "FULL-AFTER-REFUSAL") {
								found = true
							}
						}
					}
					if found != (mode == "proven") || (mode != "proven" && childCalled) {
						var texts []string
						for _, event := range events {
							if event.Text != "" {
								texts = append(texts, event.Text)
							}
						}
						t.Fatalf("full handoff=%t child called=%t after %s: %v", found, childCalled, mode, texts)
					}
				})
			}
		}
	}
}

func TestSameRunPreservesHandoffAfterProvenBuiltinRefusal(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, phase := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			t.Run(loop+"/"+string(phase), func(t *testing.T) {
				name, args := "delegate_researcher", `{"task":"child-task"}`
				if loop == LoopLegacy {
					name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
				}
				snap := agentSnap()
				snap.Hooks = map[string]registry.HookSpec{"deny-echo": {Event: phase, Matcher: regexp.MustCompile(`^echo$`), Command: "exit 2", Path: t.TempDir() + "/hook.yaml"}}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"root-task":  {{toolCall: "echo", args: `{"text":"blocked"}`}, {toolCall: name, args: args}, {content: "done"}},
					"child-task": {{content: strings.Repeat("evidence ", 1000) + "SAME-RUN-TAIL"}},
				}}}
				a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
				a.SetHookRunner(&hooks.Runner{Snapshot: func() registry.Snapshot { return snap }})
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snap) })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "same-run-refusal-" + loop, Goal: "root-task", Model: "prov/m1"}))
				gen.mu.Lock()
				defer gen.mu.Unlock()
				for _, call := range gen.calls {
					for _, msg := range call {
						if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "SAME-RUN-TAIL") {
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
				t.Fatalf("full handoff after same-run refusal was omitted: %v", texts)
			})
		}
	}
}
