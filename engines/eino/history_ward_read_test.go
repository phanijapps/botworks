package eino

import (
	"context"
	"strings"
	"testing"

	"zbot/shard/engine/store"
)

func TestUnrecordedPriorReadStopsContinuation(t *testing.T) {
	for _, child := range []bool{false, true} {
		t.Run(map[bool]string{false: "root", true: "child"}[child], func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
			const sid = "unrecorded-ward-read"
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			goal, err := a.st.Append(store.Message{ID: "goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "original"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
			if err != nil {
				t.Fatal(err)
			}
			execution, agent := root, "root"
			if child {
				execution, err = a.st.CreateAuditedChildExecution(sid, root, "researcher", root, attempt)
				if err != nil {
					t.Fatal(err)
				}
				agent = "researcher"
			}
			if _, err = a.st.Append(store.Message{ID: "unknown-read", SessionID: sid, ExecutionID: execution, Agent: agent, Role: "tool", ToolName: "read", ToolCallID: "call", Content: "private source"}); err != nil {
				t.Fatal(err)
			}
			if err = a.st.SaveDelegationView("unknown-read", "private source", true); err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: "answer", SessionID: sid, ExecutionID: root, Role: "assistant", Content: "derived private source"}); err != nil {
				t.Fatal(err)
			}
			if err = a.st.FinishGoalAttempt(attempt, "completed"); err != nil {
				t.Fatal(err)
			}
			followup, err := a.st.Append(store.Message{ID: "followup", SessionID: sid, ExecutionID: root, Role: "user", Content: "continue"})
			if err != nil {
				t.Fatal(err)
			}
			next, err := a.st.BeginGoalAttempt(sid, root, followup.ID, "test", "test", followup.Seq, "fingerprint", false)
			if err != nil {
				t.Fatal(err)
			}
			in := runInput{sessionID: sid, execID: root, goal: "continue", attemptID: &next, attemptStartSeq: &followup.Seq, historyPolicy: &historyPolicy{}}
			if _, err = a.exactRootWindow(t.Context(), in); err == nil || !strings.Contains(err.Error(), "read result lacks authorization provenance") {
				t.Fatalf("unrecorded read was not refused: %v", err)
			}
		})
	}
}

func TestHistoricalWardReadRequiresOriginalWardAtAdmission(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
	const sid = "historical-ward-read"
	configureNativeWard(t, a, newWardVault(t), sid)
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "original"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "intent", SessionID: sid, ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"call","function":{"name":"read","arguments":"{\"path\":\"source.md\"}"}}]`}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "read-result", SessionID: sid, ExecutionID: root, Agent: "root", Role: "tool", ToolName: "read", ToolCallID: "call", Content: "ward source"}); err != nil {
		t.Fatal(err)
	}
	host := a.wardHost(sid)
	identity, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ref := store.WardReadHistoryReference{MessageID: "read-result", SessionID: sid, RootID: root, ExecutionID: root, Agent: "root", AttemptID: attempt, Ward: identity}
	guard := func(prepare, commit func() error) error { return host.WithSourceCommit(identity, prepare, commit) }
	if _, err = a.st.SaveWardReadHistory(t.Context(), ref, `{"path":"source.md"}`, "ward source", guard); err != nil {
		t.Fatal(err)
	}
	if err = a.st.FinishGoalAttempt(attempt, "completed"); err != nil {
		t.Fatal(err)
	}
	followup, err := a.st.Append(store.Message{ID: "followup", SessionID: sid, ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := a.st.BeginGoalAttempt(sid, root, followup.ID, "test", "test", followup.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{}
	in := runInput{sessionID: sid, execID: root, goal: "continue", attemptID: &next, attemptStartSeq: &followup.Seq, historyPolicy: p, wardHost: host}
	if _, err = a.exactRootWindow(t.Context(), in); err != nil {
		t.Fatalf("history reconstruction: %v", err)
	}
	bound := false
	admit := func() error { return a.admitHistoryHooks(context.Background(), p, nil, func() { bound = true }) }
	if err = admit(); err != nil || !bound {
		t.Fatalf("unchanged ward rejected: %v", err)
	}
	host.Leave()
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatal("saved ward evidence admitted after leaving the ward")
	}
}
