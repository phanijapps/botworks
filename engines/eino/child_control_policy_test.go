package eino

import (
	"fmt"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestDelegatedBuiltinIsRecordedAndReauthorized(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"echo"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "parent answer"}},
				"child source": {{toolCall: "echo", args: `{"text":"child fact"}`}, {content: "child fact"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.toolProv = standInProvider{}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "child-control-" + loop
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			var count int
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_control_history_v1 WHERE session_id=?`, sid).Scan(&count); err != nil || count != 1 || !completed(first) {
				t.Fatalf("child occurrence=%d err=%v events=%+v", count, err, first)
			}
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if !completed(second) {
				t.Fatalf("authorized continuation failed: %+v", second)
			}
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_control_history_v1 WHERE session_id=?`, sid).Scan(&count); err != nil || count != 1 {
				t.Fatalf("child tool repeated: %d %v", count, err)
			}
			spec = snap.Agents["researcher"]
			spec.Tools = []string{}
			snap.Agents["researcher"] = spec
			calls := gen.callCount()
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "after revoke", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("revoked child source reached another model")
			}
			for _, event := range events {
				if strings.Contains(event.Text, "agent tool policy") {
					return
				}
			}
			t.Fatalf("missing source policy denial: %+v", events)
		})
	}
}

func TestDelegatedBuiltinMissingReceiptStopsContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"echo"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "parent answer"}},
				"child source": {{toolCall: "echo", args: `{"text":"child fact"}`}, {content: "child fact"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.toolProv = standInProvider{}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "child-control-missing-" + loop
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			if !completed(first) {
				t.Fatalf("first run failed: %+v", first)
			}
			if _, err := a.st.DB().Exec(`DELETE FROM guarded_child_control_history_v1 WHERE session_id=?`, sid); err != nil {
				t.Fatal(err)
			}
			calls := gen.callCount()
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("model saw child-derived history after source receipt deletion")
			}
			for _, event := range events {
				if strings.Contains(event.Text, "child builtin result lacks authorization provenance") {
					return
				}
			}
			t.Fatalf("missing child source denial: %+v", events)
		})
	}
}

func TestEarlierSiblingIsRecheckedForDelegatedBuiltin(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			snap := agentSnap()
			for _, name := range []string{"researcher", "planner"} {
				spec := snap.Agents[name]
				spec.Tools, spec.RequireToolUse, spec.MaxDepth = []string{"echo"}, false, 2
				snap.Agents[name] = spec
			}
			call := func(agent, task string) fakeGenStep {
				if loop == LoopLegacy {
					return fakeGenStep{toolCall: "delegate_agent", args: fmt.Sprintf(`{"agent":%q,"task":%q}`, agent, task)}
				}
				return fakeGenStep{toolCall: "delegate_" + agent, args: fmt.Sprintf(`{"task":%q}`, task)}
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":     {call("planner", "earlier sibling"), call("researcher", "source child"), {content: "parent answer"}},
				"earlier sibling": {{content: "sibling answer"}},
				"source child":    {{toolCall: "echo", args: `{"text":"source"}`}, {content: "child answer"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.toolProv = standInProvider{}
			a.SetDepthCap(2)
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "control-sibling-" + loop
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			if !completed(first) {
				t.Fatalf("first run failed: %+v", first)
			}
			baseline := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "baseline continuation", Model: "prov/m1"}))
			if !completed(baseline) {
				t.Fatalf("authorized sibling continuation failed: %+v", baseline)
			}
			spec := snap.Agents["planner"]
			spec.Tools = []string{}
			snap.Agents["planner"] = spec
			calls := gen.callCount()
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("model saw source-derived history after sibling revocation")
			}
			for _, event := range events {
				if strings.Contains(event.Text, "agent tool policy") {
					return
				}
			}
			t.Fatalf("missing sibling policy denial: %+v", events)
		})
	}
}

func TestDelegatedBuiltinRefusalContinuesWithoutReplaying(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, stage := range []string{"before", "after"} {
			t.Run(loop+"/"+stage, func(t *testing.T) {
				t.Parallel()
				snap := agentSnap()
				spec := snap.Agents["researcher"]
				spec.Tools, spec.RequireToolUse = []string{"echo"}, false
				snap.Agents["researcher"] = spec
				delegate, args := "delegate_researcher", `{"task":"child source"}`
				if loop == LoopLegacy {
					delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"parent goal":  {{toolCall: delegate, args: args}, {content: "parent answer"}},
					"child source": {{toolCall: "echo", args: `{"text":"BLOCKME"}`}, {content: "child answer"}},
				}}}
				a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
				a.toolProv = standInProvider{}
				a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				if stage == "before" {
					a.hooks = denyBuiltinBeforeCall{}
				} else {
					a.hooks = blockingHook{needle: "BLOCKME"}
				}
				sid := "child-refusal-" + loop + stage
				if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"})); !completed(events) {
					t.Fatalf("first run: %+v", events)
				}
				var count int
				if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_control_history_v1 WHERE session_id=? AND class='refusal.echo.v1'`, sid).Scan(&count); err != nil || count != 1 {
					t.Fatalf("refusal receipt=%d: %v", count, err)
				}
				a.hooks = nil
				if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"})); !completed(events) {
					t.Fatalf("continuation: %+v", events)
				}
				if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id=? AND role='tool' AND tool_name='echo'`, sid).Scan(&count); err != nil || count != 1 {
					t.Fatalf("tool repeated=%d: %v", count, err)
				}
				if _, err := a.st.DB().Exec(`UPDATE delegation_result_views SET view='changed' WHERE message_id IN (SELECT message_id FROM guarded_child_control_history_v1 WHERE session_id=?)`, sid); err != nil {
					t.Fatal(err)
				}
				calls := gen.callCount()
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "after tampering", Model: "prov/m1"}))
				if gen.callCount() != calls {
					t.Fatal("tampered refusal reached model")
				}
			})
		}
	}
}
