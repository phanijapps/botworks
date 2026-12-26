package eino

import (
	"database/sql"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// If candidate persistence fails, the exact write-up can still be durable.
// The parent must not silently continue with only its compact receipt.
func TestMissingHandoffCandidateStopsParent(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			name, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"root-task":  {{toolCall: name, args: args}, {content: "parent resumed"}},
				"child-task": {{content: "approved child write-up"}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			a.mcpAdmission = func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() }
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if _, err := db.Exec(`CREATE TRIGGER reject_candidate BEFORE INSERT ON delegation_evidence_manifests_v1 BEGIN SELECT RAISE(ABORT, 'forced candidate failure'); END`); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "missing-candidate-" + loop, Goal: "root-task", Model: "prov/m1"}))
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
				if strings.Contains(event.Text, "complete delegation evidence is unavailable") {
					return
				}
			}
			t.Fatal("missing actionable evidence error")
		})
	}
}

func TestMissingNestedHandoffCandidateStopsParent(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "missing-nested-" + loop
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
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: outer, args: outerArgs}, {content: "parent resumed"}},
				"plan-task":  {{toolCall: inner, args: innerArgs}, {content: "outer result"}},
				"child-task": {{content: "nested result"}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			a.depthCap = 2
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if _, err := db.Exec(`CREATE TRIGGER reject_nested_candidate BEFORE INSERT ON delegation_evidence_manifests_v1 WHEN (SELECT execution_id FROM messages WHERE id=NEW.message_id) NOT LIKE 'exec-root-%' BEGIN SELECT RAISE(ABORT, 'forced nested candidate failure'); END`); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			for _, event := range events {
				if strings.Contains(event.Text, "complete nested delegation evidence is unavailable") {
					return
				}
			}
			t.Fatal("missing actionable nested evidence error")
		})
	}
}

func TestHandoffRoundSaveFailureStopsParent(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			name, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"root-task":  {{toolCall: name, args: args}, {content: "parent resumed"}},
				"child-task": {{content: "approved child write-up"}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if _, err := db.Exec(`CREATE TRIGGER reject_round BEFORE INSERT ON delegation_round_manifest_v1 BEGIN SELECT RAISE(ABORT, 'forced round failure'); END`); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "round-failure-" + loop, Goal: "root-task", Model: "prov/m1"}))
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
				if strings.Contains(event.Text, "complete delegation evidence could not be saved") {
					return
				}
			}
			t.Fatal("missing actionable round persistence error")
		})
	}
}
