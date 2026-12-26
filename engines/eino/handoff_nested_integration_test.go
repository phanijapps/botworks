package eino

import (
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestNestedHandoffDeliversApprovedWriteupsAndSources(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "nested-full-" + loop
			outerName, outerArgs := "delegate_planner", `{"task":"plan-task"}`
			innerName, innerArgs := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				outerName, outerArgs = dispatchDelegateTool, `{"agent":"planner","task":"plan-task"}`
				innerName, innerArgs = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			var revoked atomic.Bool
			snapshot := func() registry.Snapshot {
				snap := agentSnap()
				planner := snap.Agents["planner"]
				planner.MaxDepth = 2
				snap.Agents["planner"] = planner
				researcher := snap.Agents["researcher"]
				researcher.Tools = []string{"echo"}
				if revoked.Load() {
					researcher.Tools = []string{}
				}
				snap.Agents["researcher"] = researcher
				return snap
			}
			laterArgs := `{"task":"later-task"}`
			if loop == LoopLegacy {
				laterArgs = `{"agent":"researcher","task":"later-task"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: outerName, args: outerArgs}, {toolCall: innerName, args: laterArgs}, {content: "done"}},
				"plan-task":  {{toolCall: innerName, args: innerArgs}, {content: "outer write-up"}},
				"child-task": {{toolCall: "echo", args: `{"text":"NESTED-SOURCE"}`}, {content: "NESTED-WRITEUP"}},
				"later-task": {{content: "LATER-WRITEUP"}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			a.depthCap = 2
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			found, later := false, false
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == outerName && strings.Contains(msg.Content, "outer write-up") && strings.Contains(msg.Content, "NESTED-WRITEUP") && strings.Contains(msg.Content, "NESTED-SOURCE") {
						found = true
					}
					if msg.Role == "tool" && msg.ToolName == innerName && strings.Contains(msg.Content, "LATER-WRITEUP") {
						later = true
					}
				}
			}
			gen.mu.Unlock()
			if !found {
				t.Fatalf("parent did not receive complete nested evidence: %+v", events)
			}
			if !later {
				t.Fatal("later delegation did not deliver its full write-up")
			}
			path := a.st.Path()
			if err := a.st.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = reopened.Close() }()
			a.st = reopened
			gen.mu.Lock()
			before := len(gen.calls)
			gen.mu.Unlock()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			gen.mu.Lock()
			replayed := false
			for _, call := range gen.calls[before:] {
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == outerName && strings.Contains(msg.Content, "NESTED-WRITEUP") && strings.Contains(msg.Content, "NESTED-SOURCE") {
						replayed = true
					}
				}
			}
			gen.mu.Unlock()
			if !replayed {
				t.Fatal("continuation did not receive reauthorized nested evidence")
			}
			revoked.Store(true)
			gen.mu.Lock()
			beforeRevocation := len(gen.calls)
			gen.mu.Unlock()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after revocation", Model: "prov/m1"}))
			gen.mu.Lock()
			afterRevocation := len(gen.calls)
			gen.mu.Unlock()
			if afterRevocation != beforeRevocation {
				t.Fatal("provider received nested evidence after its source permission was revoked")
			}
		})
	}
}

func TestNestedHandoffPreservesEvidenceLargerThan256KiB(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "large-nested-" + loop
			outer, outerArgs := "delegate_planner", `{"task":"plan-task"}`
			inner, innerArgs := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				outer, outerArgs = dispatchDelegateTool, `{"agent":"planner","task":"plan-task"}`
				inner, innerArgs = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			snapshot := func() registry.Snapshot {
				snap := agentSnap()
				planner := snap.Agents["planner"]
				planner.MaxDepth = 2
				snap.Agents["planner"] = planner
				return snap
			}
			large := strings.Repeat("source evidence ", 17000) + "END-OF-LARGE-EVIDENCE"
			if len(large) <= 256*1024 {
				t.Fatal("fixture must exceed the former capture limit")
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: outer, args: outerArgs}, {content: "done"}},
				"plan-task":  {{toolCall: inner, args: innerArgs}, {content: "outer result"}},
				"child-task": {{content: large}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			a.depthCap = 2
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
			a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 1000000 })})
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			defer gen.mu.Unlock()
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == outer && strings.Contains(msg.Content, large) {
						return
					}
				}
			}
			t.Fatal("parent did not receive the complete large nested write-up")
		})
	}
}
