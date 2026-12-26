package eino

import (
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestLiveWardReadPersistsAndRechecksAcrossContinuation(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, child := range []bool{false, true} {
			t.Run(loop+map[bool]string{false: "/root", true: "/child"}[child], func(t *testing.T) {
				t.Parallel()
				sid := "live-ward-" + loop + map[bool]string{false: "-root", true: "-child"}[child]
				rootSteps := []fakeGenStep{{toolCall: "read", args: `{"path":"stock-analysis.md"}`}, {content: "first answer"}, {content: "continuation answer"}}
				scripts := map[string][]fakeGenStep{"research goal": rootSteps}
				if child {
					tool, args := "delegate_researcher", `{"task":"child read"}`
					if loop == LoopLegacy {
						tool, args = dispatchDelegateTool, `{"agent":"researcher","task":"child read"}`
					}
					scripts["research goal"] = []fakeGenStep{{toolCall: tool, args: args}, {content: "first answer"}, {content: "continuation answer"}}
					scripts["child read"] = []fakeGenStep{{toolCall: "read", args: `{"path":"stock-analysis.md"}`}, {content: "child answer"}}
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: scripts}}
				var revoked atomic.Bool
				snapshot := func() registry.Snapshot {
					allowed := []string{"read"}
					if revoked.Load() {
						allowed = []string{}
					}
					return registry.Snapshot{Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", Description: "Research", SystemPrompt: "Research", Tools: allowed, MaxDepth: 0}}}
				}
				a := newADKDelegating(t, gen, snapshot)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				configureNativeWard(t, a, newWardVault(t), sid)
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1"}))
				root := "exec-root-" + sid
				snap, err := a.st.ExactRootSnapshotWithNative(t.Context(), sid, root, 100, 1024*1024)
				if err != nil || len(snap.WardReads) != 1 || (snap.WardReads[0].Reference.ExecutionID != root) != child {
					t.Fatalf("live read receipt: %+v %v", snap.WardReads, err)
				}
				found := false
				for _, call := range gen.calls {
					for _, msg := range call {
						found = found || strings.Contains(msg.Content, "the canonical page")
					}
				}
				if !found {
					t.Fatal("approved ward content did not reach the model")
				}
				before := gen.callCount()
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue research", Model: "prov/m1", ResearchContinuation: true}))
				if gen.callCount() <= before {
					t.Fatal("continuation could not use unchanged ward evidence")
				}
				if child {
					revoked.Store(true)
					before = gen.callCount()
					drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after revocation", Model: "prov/m1", ResearchContinuation: true}))
					if gen.callCount() != before {
						t.Fatal("revoked source agent's ward evidence reached a model")
					}
					revoked.Store(false)
				}
				db, err := sql.Open("sqlite", a.st.Path())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = db.Close() }()
				if _, err = db.Exec(`DELETE FROM ward_read_history_v1 WHERE message_id=?`, snap.WardReads[0].Reference.MessageID); err != nil {
					t.Fatal(err)
				}
				before = gen.callCount()
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after lost receipt", Model: "prov/m1", ResearchContinuation: true}))
				if gen.callCount() != before {
					t.Fatal("unrecorded historical read reached a model")
				}
			})
		}
	}
}
