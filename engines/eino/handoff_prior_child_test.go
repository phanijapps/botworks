package eino

import (
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestContinuationRetainsPriorDelegatedSource(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, mode := range []string{"authorized", "source revoked"} {
			t.Run(loop+"/"+mode, func(t *testing.T) {
				name, first, second := "delegate_researcher", `{"task":"first-child"}`, `{"task":"second-child"}`
				if loop == LoopLegacy {
					name, first, second = dispatchDelegateTool, `{"agent":"researcher","task":"first-child"}`, `{"agent":"researcher","task":"second-child"}`
				}
				revoked := false
				snapshot := func() registry.Snapshot {
					snap := agentSnap()
					researcher := snap.Agents["researcher"]
					researcher.Tools = []string{"echo"}
					researcher.MaxDepth = 2
					if revoked {
						researcher.Tools = []string{}
					}
					snap.Agents["researcher"] = researcher
					return snap
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"root-task":    {{toolCall: name, args: first}, {content: "first answer"}, {toolCall: name, args: second}, {content: "done"}},
					"first-child":  {{toolCall: "echo", args: `{"text":"PRIOR-CHILD-SOURCE"}`}, {content: "first child answer"}},
					"second-child": {{content: strings.Repeat("new evidence ", 700) + "NEW-CHILD-TAIL"}},
				}}}
				a := newADKDelegating(t, gen, snapshot)
				a.depthCap = 2
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				sid := "prior-child-source-" + loop
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "root-task", Model: "prov/m1"}))
				if mode == "source revoked" {
					revoked = true
				}
				gen.mu.Lock()
				before := len(gen.calls)
				gen.mu.Unlock()
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue-task", Model: "prov/m1"}))
				gen.mu.Lock()
				defer gen.mu.Unlock()
				found, childCalled, leakedSource, leakedTail := false, false, false, false
				for _, call := range gen.calls[before:] {
					for _, msg := range call {
						if mode == "source revoked" {
							leakedSource = leakedSource || strings.Contains(msg.Content, "PRIOR-CHILD-SOURCE")
							leakedTail = leakedTail || strings.Contains(msg.Content, "NEW-CHILD-TAIL")
						}
						if msg.Role == "user" && msg.Content == "second-child" {
							childCalled = true
						}
						if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "NEW-CHILD-TAIL") && strings.Contains(msg.Content, "PRIOR-CHILD-SOURCE") {
							found = true
						}
					}
				}
				if found != (mode == "authorized") || (mode == "source revoked" && (childCalled || leakedSource || leakedTail)) {
					var texts []string
					for _, event := range events {
						if event.Text != "" {
							texts = append(texts, event.Text)
						}
					}
					t.Fatalf("source delivered=%t child called=%t leaked source=%t tail=%t: %v", found, childCalled, leakedSource, leakedTail, texts)
				}
			})
		}
	}
}
