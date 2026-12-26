package eino

import (
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestFailedWardReadDoesNotBlockContinuation(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, active := range []bool{false, true} {
			t.Run(loop+map[bool]string{false: "/unhosted", true: "/missing-file"}[active], func(t *testing.T) {
				t.Parallel()
				sid := "failed-read-" + loop + map[bool]string{false: "-unhosted", true: "-missing"}[active]
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"research goal": {{toolCall: "read", args: `{"path":"missing.md"}`}, {content: "first answer"}, {content: "continued"}},
				}}}
				a := newADKDelegating(t, gen, agentSnap)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				vault := newWardVault(t)
				if active {
					configureNativeWard(t, a, vault, sid)
				} else {
					a.SetWardProvider(vault)
					a.SetWardBinder(func(session, ward string) {
						if err := a.st.SetSessionWard(session, ward); err != nil {
							t.Errorf("bind ward: %v", err)
						}
					})
				}
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1"}))
				root := "exec-root-" + sid
				snapshot, err := a.st.ExactRootSnapshotWithNative(t.Context(), sid, root, 100, 1024*1024)
				if err != nil || len(snapshot.WardReads) != 1 || !snapshot.WardReads[0].Reference.Failed {
					t.Fatalf("failed read receipt: %+v %v", snapshot.WardReads, err)
				}
				evidence, err := a.st.SnapshotWardReadEvidence(t.Context(), sid, root, snapshot.WardReads)
				if err != nil || len(evidence) != 1 || !evidence[0].Failed || evidence[0].Text != store.WardReadFailure {
					t.Fatalf("failed read evidence: %+v %v", evidence, err)
				}
				found := false
				for _, call := range gen.calls {
					for _, msg := range call {
						found = found || strings.Contains(msg.Content, store.WardReadFailure)
					}
				}
				if !found {
					t.Fatal("fixed read failure did not reach model")
				}
				if !active {
					if err := a.EnsureWard(t.Context(), sid, "stock-analysis"); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { a.DropWard(sid) })
				}
				before := gen.callCount()
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", ResearchContinuation: true}))
				if gen.callCount() <= before {
					t.Fatal("failed read blocked continuation")
				}
			})
		}
	}
}

func TestFailedChildWardReadSurvivesSourceAgentRevocation(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			sid := "failed-child-read-" + loop
			tool, args := "delegate_researcher", `{"task":"child read"}`
			if loop == LoopLegacy {
				tool, args = dispatchDelegateTool, `{"agent":"researcher","task":"child read"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"research goal": {{toolCall: tool, args: args}, {content: "first answer"}, {content: "continued"}},
				"child read":    {{toolCall: "read", args: `{"path":"missing.md"}`}, {content: "child failed to read"}},
			}}}
			var revoked atomic.Bool
			snapshot := func() registry.Snapshot {
				allowed := []string{"read"}
				if revoked.Load() {
					allowed = []string{}
				}
				return registry.Snapshot{Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", Description: "Research", SystemPrompt: "Research", Tools: allowed}}}
			}
			a := newADKDelegating(t, gen, snapshot)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			configureNativeWard(t, a, newWardVault(t), sid)
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1"}))
			root := "exec-root-" + sid
			saved, err := a.st.ExactRootSnapshotWithNative(t.Context(), sid, root, 100, 1024*1024)
			if err != nil || len(saved.WardReads) != 1 || !saved.WardReads[0].Reference.Failed || saved.WardReads[0].Reference.ExecutionID == root {
				t.Fatalf("failed child receipt: %+v %v", saved.WardReads, err)
			}
			revoked.Store(true)
			before := gen.callCount()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", ResearchContinuation: true}))
			if gen.callCount() <= before {
				t.Fatal("fixed failure was treated as protected source evidence")
			}
		})
	}
}
