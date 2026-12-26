package eino

import (
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestDelegationBlankCompletionNeedsARequestedWrite(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, want string
		steps      []fakeGenStep
	}{
		{"reasoning only", "FAILED", []fakeGenStep{{reasoning: "private reasoning without final answer"}}},
		{"requested write", "SUCCEEDED", []fakeGenStep{{toolCall: "write", args: `{"path":"outputs/result.md","content":"Evidence"}`}, {content: " \n"}}},
		{"unrequested write", "FAILED", []fakeGenStep{{toolCall: "write", args: `{"path":"outputs/other.md","content":"Evidence"}`}, {content: " \n"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sid = "blank-delegation"
			snap := agentSnap()
			worker := snap.Agents["researcher"]
			worker.Tools = []string{"write"}
			snap.Agents["researcher"] = worker
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: "delegate_researcher", args: `{"task":"child-task save outputs/result.md"}`}, {content: "parent done"}},
				"child-task": tc.steps,
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			vault := newWardVault(t)
			a.SetWardProvider(vault)
			if err := a.EnsureWard(t.Context(), sid, "stock-analysis"); err != nil {
				t.Fatal(err)
			}
			var handoff *domain.DelegationHandoff
			for _, ev := range drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"})) {
				if ev.Kind == domain.EventDelegationCompleted && ev.Delegation != nil {
					handoff = ev.Delegation.Handoff
				}
			}
			if handoff == nil || handoff.Status != "COMPLETED" || handoff.Outcome != tc.want || handoff.Response.Summary == "" {
				t.Fatalf("want runtime completion with %s outcome: %+v", tc.want, handoff)
			}
			live := lastToolResult(gen.calls[len(gen.calls)-1])
			if live == nil || strings.Contains(live.Content, "private reasoning") {
				t.Fatal("reasoning-only result leaked instead of a usable handoff")
			}
		})
	}
}

func TestOversizedDelegationRangeIsCappedWithinScope(t *testing.T) {
	t.Parallel()
	const sid, id = "reader-cap", "oversized-range"
	a := newADKDelegating(t, &routingGenerator{}, nil)
	exec := seedReplaySession(t, a, sid)
	body := strings.Repeat("€", 5000)
	if _, err := a.st.Append(store.Message{ID: id, SessionID: sid, ExecutionID: exec, Role: "tool", ToolName: "delegate_researcher", Content: body}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveDelegationView(id, "bounded", true); err != nil {
		t.Fatal(err)
	}
	r := delegationReader{st: a.st, in: runInput{sessionID: sid, execID: exec}}
	for _, offset := range []int{0, 4095} {
		if res := readDelegateRange(t, r, id, offset, 14000); res.Err == nil {
			t.Fatal("unverified raw range was readable")
		}
	}
	if res := readDelegateRange(t, r, id, -1, 14000); res.Err == nil {
		t.Fatal("negative offset was accepted")
	}
	r.in.execID = "another-execution"
	if res := readDelegateRange(t, r, id, 0, 14000); res.Err == nil {
		t.Fatal("oversized read bypassed ownership")
	}
}
