package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"zbot/zh/domain"
	"zbot/zh/progress"
)

func TestHandoffOnlyIncludesChildSharedFeedReferences(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("feed-handoff", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateGuardedChildExecution("feed-handoff", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.st.CreateGuardedChildExecution("feed-handoff", root, "other")
	if err != nil {
		t.Fatal(err)
	}
	state := a.st.SessionStateOf().Writer(nil)
	a.stateFor = func(string) domain.SessionState { return state }
	actor := domain.Actor{SessionID: "feed-handoff", ExecutionID: child, Agent: "worker"}
	private, err := state.Post(t.Context(), actor, domain.PostRequest{Claim: "private sentinel"})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := state.Repost(t.Context(), actor, private.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	otherActor := domain.Actor{SessionID: "feed-handoff", ExecutionID: other, Agent: "other"}
	otherPost, err := state.Post(t.Context(), otherActor, domain.PostRequest{Claim: "other private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.Repost(t.Context(), otherActor, otherPost.ID, ""); err != nil {
		t.Fatal(err)
	}
	h := domain.DelegationHandoff{Status: "COMPLETED", Outcome: "SUCCEEDED", Response: domain.DelegationHandoffResponse{Summary: "summary"}, NextSteps: []domain.DelegationHandoffStep{}, Artifacts: []domain.DelegationHandoffArtifact{}}
	raw, _ := json.Marshal(h)
	h, encoded := a.addSharedFeedReferences(t.Context(), runInput{sessionID: "feed-handoff", execID: root}, &domain.DelegationResult{Completion: &domain.DelegationPayload{ExecutionID: child}}, h, string(raw))
	if len(h.SharedFeedRefs) != 1 || h.SharedFeedRefs[0] != shared.ID || strings.Contains(encoded, "private sentinel") || strings.Contains(encoded, otherPost.ID) {
		t.Fatalf("unsafe refs: %s", encoded)
	}
	page, err := state.ReadFeed(t.Context(), domain.Actor{SessionID: "feed-handoff", ExecutionID: root, Orchestrator: true}, domain.SharedFeed, "", 100)
	if err != nil || len(page.Posts) != 2 {
		t.Fatalf("shared reader: %+v %v", page, err)
	}
}

type denyRepostHook struct{}

func (denyRepostHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookPostToolUse && event.ToolName == repostToolName && strings.Contains(event.Payload["output"].(string), "DENIED-SENTINEL") {
		return domain.HookDecision{Action: domain.HookBlock, Reason: "DENIED-SENTINEL"}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

type echoFeedHook struct{ action domain.HookAction }

func (h echoFeedHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.ToolName == readFeedToolName && event.Event == domain.HookPostToolUse {
		text, _ := event.Payload["output"].(string)
		return domain.HookDecision{Action: h.action, Reason: text, Context: map[string]any{"echo": text}}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

type echoChildStopHook struct{}

func (echoChildStopHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookSubagentStop {
		return domain.HookDecision{Action: domain.HookWarn, Reason: "hook-private-sentinel", Context: map[string]any{"private": "hook-private-sentinel"}}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func TestChildStopHookCannotEchoFeedDerivedReason(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("child-stop-private", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateGuardedChildExecution("child-stop-private", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	a.hooks = echoChildStopHook{}
	p := &historyPolicy{}
	p.markFeedInspected() // a denied read may still have exposed its page to a hook
	in := runInput{sessionID: "child-stop-private", execID: child, agentName: "worker", isChild: true, historyPolicy: p}
	events := make(chan domain.TimelineEvent, 5)
	decision := a.runHook(t.Context(), events, in, domain.HookEvent{Event: domain.HookSubagentStop, SessionID: in.sessionID, Payload: map[string]any{"agent": "worker"}})
	if decision.Action != domain.HookWarn || strings.Contains(decision.Reason, "hook-private-sentinel") {
		t.Fatalf("unsafe decision: %+v", decision)
	}
	close(events)
	for event := range events {
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "hook-private-sentinel") {
			t.Fatal("private stop reason leaked live")
		}
	}
	stored, err := a.st.Events(in.sessionID, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range stored {
		if strings.Contains(event.Payload, "hook-private-sentinel") {
			t.Fatal("private stop reason leaked in replay")
		}
	}
}

func TestFeedHookCannotEchoPrivatePageIntoEventsOrDenial(t *testing.T) {
	t.Parallel()
	for _, action := range []domain.HookAction{domain.HookAllow, domain.HookBlock} {
		t.Run(string(action), func(t *testing.T) {
			a := newADKDelegating(t, &routingGenerator{}, nil)
			sid := "feed-hook-" + string(action)
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateGuardedChildExecution(sid, root, "worker")
			if err != nil {
				t.Fatal(err)
			}
			actor := domain.Actor{SessionID: sid, ExecutionID: child, Agent: "worker"}
			state := a.st.SessionStateOf().Writer(nil)
			if _, err = state.Post(t.Context(), actor, domain.PostRequest{Claim: "private-feed-sentinel"}); err != nil {
				t.Fatal(err)
			}
			tool := readFeedTool{base: &sessionStateTools{state: state, actor: actor, emit: func(domain.TimelineEventKind, string) {}}}
			a.hooks = echoFeedHook{action: action}
			events := make(chan domain.TimelineEvent, 20)
			in := runInput{sessionID: sid, execID: child, agentName: "worker", depth: 1, isChild: true}
			args := `{"feed":"` + child + `"}`
			view := a.executeTool(t.Context(), events, in, progress.New(), readFeedToolName, args, "read", func() domain.Result { return tool.Exec(t.Context(), args) })
			if action == domain.HookBlock && (strings.Contains(view, "private-feed-sentinel") || !strings.Contains(view, "not approved")) {
				t.Fatalf("denial leaked private page: %s", view)
			}
			if action == domain.HookAllow && !strings.Contains(view, "private-feed-sentinel") {
				t.Fatal("authorized reader lost its page")
			}
			close(events)
			for event := range events {
				data, err := json.Marshal(event)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "private-feed-sentinel") {
					t.Fatal("private feed leaked in live event")
				}
			}
			stored, err := a.st.Events(sid, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range stored {
				if strings.Contains(event.Payload, "private-feed-sentinel") {
					t.Fatal("private feed leaked in replay event")
				}
			}
		})
	}
}

func TestFeedArgumentDoesNotLeakIntoTimeline(t *testing.T) {
	t.Parallel()
	const sid = "feed-argument-private"
	const sentinel = "private-feed-argument-sentinel"
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		sid: {{toolCall: readFeedToolName, args: `{"feed":"` + sentinel + `"}`}, {content: "done"}},
	}}}
	a := newADKDelegating(t, gen, nil)
	state := a.st.SessionStateOf().Writer(nil)
	a.SetSessionState(func(string) domain.SessionState { return state }, nil, nil)
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
	if gen.callCount() != 2 {
		t.Fatalf("expected a completed feed round, got %d calls", gen.callCount())
	}
	for _, event := range events {
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), sentinel) {
			t.Fatal("private feed argument leaked into live event")
		}
	}
	stored, err := a.st.Events(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range stored {
		if strings.Contains(event.Payload, sentinel) {
			t.Fatal("private feed argument leaked into replay")
		}
	}
}

func TestDeniedRepostNeverBecomesShared(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("denied-feed", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateGuardedChildExecution("denied-feed", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	state := a.st.SessionStateOf().Writer(nil)
	actor := domain.Actor{SessionID: "denied-feed", ExecutionID: child, Agent: "worker"}
	post, err := state.Post(t.Context(), actor, domain.PostRequest{Claim: "DENIED-SENTINEL"})
	if err != nil {
		t.Fatal(err)
	}
	base := &sessionStateTools{state: state, actor: actor, emit: func(domain.TimelineEventKind, string) {}}
	tool := repostTool{base: base}
	a.hooks = denyRepostHook{}
	in := runInput{sessionID: "denied-feed", execID: child, agentName: "worker", isChild: true}
	args := `{"post_id":"` + post.ID + `"}`
	events := make(chan domain.TimelineEvent, 30)
	result := a.executeTool(t.Context(), events, in, progress.New(), repostToolName, args, "call", func() domain.Result { return tool.Exec(t.Context(), args) })
	if !strings.Contains(result, "not approved") || strings.Contains(result, "DENIED-SENTINEL") {
		t.Fatalf("hook did not deny: %s", result)
	}
	close(events)
	for event := range events {
		data, _ := json.Marshal(event)
		if strings.Contains(string(data), "DENIED-SENTINEL") {
			t.Fatalf("private candidate in stream: %s", data)
		}
	}
	stored, err := a.st.Events("denied-feed", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range stored {
		if strings.Contains(event.Payload, "DENIED-SENTINEL") {
			t.Fatal("private candidate in event replay")
		}
	}
	page, err := state.ReadFeed(t.Context(), domain.Actor{SessionID: "denied-feed", ExecutionID: root, Orchestrator: true}, domain.SharedFeed, "", 100)
	if err != nil || len(page.Posts) != 0 {
		t.Fatalf("denied promotion visible: %+v %v", page, err)
	}
}

type failingStagedState struct{ fakeState }

func (*failingStagedState) PrepareRepost(context.Context, domain.Actor, string, string) (string, string, error) {
	return "original", `{"claim":"PRIVATE-CANDIDATE"}`, nil
}
func (*failingStagedState) CommitRepost(context.Context, domain.Actor, string, string, string) (domain.Post, error) {
	return domain.Post{}, errors.New("source changed")
}

type echoingAllowHook struct{}

func (echoingAllowHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookPostToolUse {
		return domain.HookDecision{Action: domain.HookAllow, Reason: "PRIVATE-CANDIDATE", Context: map[string]any{"private": "PRIVATE-CANDIDATE"}}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}
func TestFailedStagedRepostKeepsInspectedCandidatePrivate(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("failed-feed", "research")
	if err != nil {
		t.Fatal(err)
	}
	state := &failingStagedState{}
	actor := domain.Actor{SessionID: "failed-feed", ExecutionID: root, Orchestrator: true}
	tool := repostTool{base: &sessionStateTools{state: state, actor: actor, emit: func(domain.TimelineEventKind, string) {}}}
	a.hooks = echoingAllowHook{}
	events := make(chan domain.TimelineEvent, 30)
	in := runInput{sessionID: "failed-feed", execID: root}
	args := `{"post_id":"source"}`
	output := a.executeTool(t.Context(), events, in, progress.New(), repostToolName, args, "call", func() domain.Result { return tool.Exec(t.Context(), args) })
	if !strings.Contains(output, "source changed") || strings.Contains(output, "PRIVATE-CANDIDATE") {
		t.Fatalf("unexpected result: %s", output)
	}
	close(events)
	for event := range events {
		data, _ := json.Marshal(event)
		if strings.Contains(string(data), "PRIVATE-CANDIDATE") {
			t.Fatalf("candidate in stream: %s", data)
		}
	}
	stored, err := a.st.Events("failed-feed", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range stored {
		if strings.Contains(event.Payload, "PRIVATE-CANDIDATE") {
			t.Fatal("candidate in replay")
		}
	}
}

type denyRepostPreHook struct{}

func (denyRepostPreHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookPreToolUse && event.ToolName == repostToolName {
		return domain.HookDecision{Action: domain.HookBlock, Reason: "PRIVATE-NOTE", Context: map[string]any{"note": "PRIVATE-NOTE"}}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}
func TestDeniedRepostNoteStaysOutOfHookEvents(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("pre-denied-feed", "research")
	if err != nil {
		t.Fatal(err)
	}
	a.hooks = denyRepostPreHook{}
	events := make(chan domain.TimelineEvent, 30)
	args := `{"post_id":"source","note":"PRIVATE-NOTE"}`
	result := a.executeTool(t.Context(), events, runInput{sessionID: "pre-denied-feed", execID: root}, progress.New(), repostToolName, args, "call", func() domain.Result { t.Fatal("pre-denied mutation executed"); return domain.Result{} })
	if strings.Contains(result, "PRIVATE-NOTE") || !strings.Contains(result, "not approved") {
		t.Fatalf("unsafe denial: %s", result)
	}
	close(events)
	for event := range events {
		data, _ := json.Marshal(event)
		if strings.Contains(string(data), "PRIVATE-NOTE") {
			t.Fatalf("private note in stream: %s", data)
		}
	}
	stored, err := a.st.Events("pre-denied-feed", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range stored {
		if strings.Contains(event.Payload, "PRIVATE-NOTE") {
			t.Fatal("private note in replay")
		}
	}
}

type echoGenericHook struct{}

func (echoGenericHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookPostToolUse {
		text, _ := event.Payload["output"].(string)
		return domain.HookDecision{Action: domain.HookBlock, Reason: text, Context: map[string]any{"echo": text}}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func TestRejectedGenericToolHookCannotEchoPrivateResult(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	const sid = "generic-hook-private"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	a.hooks = echoGenericHook{}
	events := make(chan domain.TimelineEvent, 20)
	in := runInput{sessionID: sid, execID: root}
	result := a.executeTool(t.Context(), events, in, progress.New(), "mcp_search", `{}`, "call", func() domain.Result { return domain.Result{Output: "private-feed-sentinel"} })
	if strings.Contains(result, "private-feed-sentinel") || result != "error: could not persist the MCP refusal" {
		t.Fatalf("unsafe hook refusal: %q", result)
	}
	close(events)
	for event := range events {
		b, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "private-feed-sentinel") {
			t.Fatal("private source leaked in live event")
		}
	}
	saved, err := a.st.Events(sid, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range saved {
		if strings.Contains(event.Payload, "private-feed-sentinel") {
			t.Fatal("private source leaked in replay")
		}
	}
}

type echoAllowHook struct{}

func (echoAllowHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	text, _ := event.Payload["output"].(string)
	return domain.HookDecision{Action: domain.HookAllow, Reason: text, Context: map[string]any{"echo": text}}, nil
}

func TestMCPResultNotReturnedWhenAuditWriteFails(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	const sid = "mcp-audit-fail"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.DB().Exec(`CREATE TRIGGER reject_mcp_tool BEFORE INSERT ON messages WHEN NEW.role='tool' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	a.hooks = echoAllowHook{}
	events := make(chan domain.TimelineEvent, 20)
	result := a.executeTool(t.Context(), events, runInput{sessionID: sid, execID: root}, progress.New(), "mcp_search", `{}`, "call", func() domain.Result { return domain.Result{Output: "unrecorded source sentinel"} })
	if strings.Contains(result, "unrecorded source sentinel") || !strings.Contains(result, "could not persist") {
		t.Fatalf("unrecorded source returned: %q", result)
	}
	close(events)
	for ev := range events {
		data, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "unrecorded source sentinel") {
			t.Fatal("unrecorded source leaked live")
		}
	}
	saved, err := a.st.Events(sid, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range saved {
		if strings.Contains(ev.Payload, "unrecorded source sentinel") {
			t.Fatal("unrecorded source leaked in replay")
		}
	}
}

func TestProjectionFailureCannotLeakThroughAllowingHook(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"mcp_search", "karta_fetch_url", "echo"} {
		t.Run(name, func(t *testing.T) {
			a := newADKDelegating(t, &routingGenerator{}, nil)
			const sid = "mcp-projection-fail"
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.DB().Exec(`CREATE TRIGGER reject_mcp_projection BEFORE INSERT ON delegation_result_views BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
				t.Fatal(err)
			}
			a.hooks = echoAllowHook{}
			events := make(chan domain.TimelineEvent, 20)
			result := a.executeTool(t.Context(), events, runInput{sessionID: sid, execID: root}, progress.New(), name, `{}`, "call", func() domain.Result { return domain.Result{Output: "projection secret sentinel"} })
			if strings.Contains(result, "projection secret sentinel") || !strings.Contains(result, "could not persist") {
				t.Fatalf("unapproved source returned: %q", result)
			}
			close(events)
			for ev := range events {
				data, err := json.Marshal(ev)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "projection secret sentinel") {
					t.Fatal("unapproved source leaked live")
				}
			}
			saved, err := a.st.Events(sid, "", 50)
			if err != nil {
				t.Fatal(err)
			}
			for _, ev := range saved {
				if strings.Contains(ev.Payload, "projection secret sentinel") {
					t.Fatal("unapproved source leaked in replay")
				}
			}
		})
	}
}

func TestMCPFailureAndStagedPayloadNeverExposeUnrecordedSource(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"error", "failed", "staged", "delegation"} {
		t.Run(kind, func(t *testing.T) {
			a := newADKDelegating(t, &routingGenerator{}, nil)
			sid := "mcp-unrecorded-" + kind
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan domain.TimelineEvent, 20)
			ran := false
			result := a.executeTool(t.Context(), events, runInput{sessionID: sid, execID: root}, progress.New(), "mcp_untrusted", `{}`, "call", func() domain.Result {
				switch kind {
				case "error":
					return domain.Result{Err: fmt.Errorf("private MCP sentinel")}
				case "failed":
					return domain.Result{Output: "private MCP sentinel", Failed: true}
				case "staged":
					return domain.Result{AfterApproval: func() (string, error) { ran = true; return "private MCP sentinel", nil }}
				default:
					return domain.Result{Output: "private MCP sentinel", Delegation: &domain.DelegationResult{Advisory: "private MCP sentinel"}}
				}
			})
			if ran || strings.Contains(result, "private MCP sentinel") || !strings.Contains(result, "MCP tool failed") {
				t.Fatalf("unsafe result: %q staged=%t", result, ran)
			}
			close(events)
			for ev := range events {
				raw, err := json.Marshal(ev)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(raw), "private MCP sentinel") {
					t.Fatal("unrecorded source leaked live")
				}
			}
			saved, err := a.st.Events(sid, "", 50)
			if err != nil {
				t.Fatal(err)
			}
			for _, ev := range saved {
				if strings.Contains(ev.Payload, "private MCP sentinel") {
					t.Fatal("unrecorded source leaked on replay")
				}
			}
		})
	}
}
