package eino

import (
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestContinuationProjectsNewLiveHandoff(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, mode := range []string{"tool-free", "missing prior proof", "prior intent count"} {
			t.Run(loop+"/"+mode, func(t *testing.T) {
				name, args := "delegate_researcher", `{"task":"child-task"}`
				if loop == LoopLegacy {
					name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"first-task": {{content: "first answer"}, {toolCall: name, args: args}, {content: "done"}},
					"child-task": {{content: strings.Repeat("evidence ", 1000) + "FULL-LIVE-CHILD-WRITEUP"}},
				}}}
				a := newADKDelegating(t, gen, agentSnap)
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				sid := "live-continuation-" + loop
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first-task", Model: "prov/m1"}))
				if mode == "missing prior proof" {
					if _, err := a.st.DB().Exec(`DELETE FROM tool_intent_attempts_v1 WHERE session_id=?`, sid); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "prior intent count" {
					if _, err := a.st.DB().Exec(`UPDATE tool_intent_attempts_v1 SET intent_count=1 WHERE session_id=?`, sid); err != nil {
						t.Fatal(err)
					}
				}
				gen.mu.Lock()
				before := len(gen.calls)
				gen.mu.Unlock()
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue-task", Model: "prov/m1"}))
				gen.mu.Lock()
				defer gen.mu.Unlock()
				found := false
				for _, call := range gen.calls[before:] {
					for _, msg := range call {
						if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "FULL-LIVE-CHILD-WRITEUP") {
							found = true
						}
					}
				}
				if found != (mode == "tool-free") {
					t.Fatalf("full handoff delivered=%t for %s; events=%d", found, mode, len(events))
				}
			})
		}
	}
}

func TestContinuationProjectsHandoffAfterAuthorizedPriorTool(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, mode := range []string{"authorized", "revoked", "receipt removed"} {
			t.Run(loop+"/"+mode, func(t *testing.T) {
				name, args := "delegate_researcher", `{"task":"child-task"}`
				if loop == LoopLegacy {
					name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"first-task": {{toolCall: "echo", args: `{"text":"PRIOR-AUTHORIZED-SOURCE"}`}, {content: "first answer"}, {toolCall: name, args: args}, {content: "done"}},
					"child-task": {{content: strings.Repeat("evidence ", 1000) + "FULL-LIVE-CHILD-WRITEUP"}},
				}}}
				revoked := false
				snapshot := func() registry.Snapshot {
					snap := agentSnap()
					researcher := snap.Agents["researcher"]
					researcher.Tools = []string{"echo"}
					if revoked {
						researcher.Tools = []string{}
					}
					snap.Agents["researcher"] = researcher
					return snap
				}
				a := newADKDelegating(t, gen, snapshot)
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				sid := "live-prior-tool-" + loop
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first-task", Model: "prov/m1"}))
				if mode == "revoked" {
					revoked = true
				}
				if mode == "receipt removed" {
					if _, err := a.st.DB().Exec(`DELETE FROM control_root_history_v1 WHERE session_id=?`, sid); err != nil {
						t.Fatal(err)
					}
				}
				gen.mu.Lock()
				before := len(gen.calls)
				gen.mu.Unlock()
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue-task", Model: "prov/m1"}))
				if mode == "revoked" {
					started, denied := false, false
					for _, event := range events {
						started = started || event.Kind == domain.EventDelegationStarted
						denied = denied || strings.Contains(event.Text, "cannot be reauthorized")
					}
					if !started || !denied {
						t.Fatalf("expected a denied delegation: started=%t denied=%t", started, denied)
					}
				}
				gen.mu.Lock()
				defer gen.mu.Unlock()
				found, leakedSource, leakedTail, childCalled := false, false, false, false
				for _, call := range gen.calls[before:] {
					for _, msg := range call {
						if msg.Role == "user" && msg.Content == "child-task" {
							childCalled = true
						}
						if msg.Role == "tool" && msg.ToolName == name {
							hasSource := strings.Contains(msg.Content, "PRIOR-AUTHORIZED-SOURCE")
							hasTail := strings.Contains(msg.Content, "FULL-LIVE-CHILD-WRITEUP")
							found = found || (hasSource && hasTail)
							leakedSource = leakedSource || hasSource
							leakedTail = leakedTail || hasTail
						}
					}
				}
				if found != (mode == "authorized") || (mode != "authorized" && leakedTail) || (mode == "receipt removed" && leakedSource) || (mode != "authorized" && childCalled) {
					var texts []string
					for _, event := range events {
						if event.Text != "" {
							texts = append(texts, event.Text)
						}
					}
					t.Fatalf("complete handoff delivered=%t, source=%t, tail=%t for %s: %v", found, leakedSource, leakedTail, mode, texts)
				}
			})
		}
	}
}
