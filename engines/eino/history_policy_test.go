package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

type historyHookGen struct {
	inner  *scriptedGen
	flip   func()
	calls  atomic.Int32
	flipAt int32
}

func (g *historyHookGen) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	out, err := g.inner.Generate(ctx, msgs, opts...)
	n := g.calls.Add(1)
	if (g.flipAt == 0 && n == 1) || (g.flipAt != 0 && n == g.flipAt) {
		g.flip()
	}
	return out, err
}

func TestCurrentRootFeedChangeStopsLaterModelCall(t *testing.T) {
	t.Parallel()
	// The legacy loop does not offer session-state tools; it is covered by
	// the historical-feed reauthorization regression below.
	for _, loop := range []string{LoopADK} {
		t.Run(loop, func(t *testing.T) {
			g := &historyHookGen{flipAt: 2, inner: &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"*": {{toolCall: readFeedToolName, args: `{"feed":"shared"}`}, {toolCall: "echo", args: `{"text":"ok"}`}, {content: "done"}},
			}}}}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "current-feed-" + loop
			root := seedReplaySession(t, a, sid)
			actor := domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}
			writer := a.st.SessionStateOf().Writer(nil)
			original, err := writer.Post(t.Context(), actor, domain.PostRequest{Claim: "current finding"})
			if err != nil {
				t.Fatal(err)
			}
			shared, err := writer.Repost(t.Context(), actor, original.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			a.SetSessionState(func(string) domain.SessionState { return writer }, nil, nil)
			g.flip = func() {
				if err := writer.Pin(t.Context(), actor, shared.ID); err != nil {
					t.Error(err)
				}
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if n := g.calls.Load(); n != 2 {
				t.Fatalf("model calls after current feed changed: %d", n)
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "feed history") && strings.Contains(ev.Text, "reauthorized")
			}
			if !found {
				t.Fatalf("missing feed authorization error: %+v", events)
			}
		})
	}
}

func TestCurrentPrivateRootFeedIsNotSentToChild(t *testing.T) {
	t.Parallel()
	snap := agentSnap()
	worker := snap.Agents["researcher"]
	worker.Tools, worker.RequireToolUse = []string{readFeedToolName, "echo"}, false
	snap.Agents["researcher"] = worker
	const sid = "current-private-feed-child"
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		sid:          {{toolCall: readFeedToolName, args: `{"feed":"orchestrator"}`}, {toolCall: "delegate_researcher", args: `{"task":"child-task"}`}, {content: "parent done"}},
		"child-task": {{content: "child must not run"}},
	}}}
	a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
	root := seedReplaySession(t, a, sid)
	actor := domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}
	writer := a.st.SessionStateOf().Writer(nil)
	if _, err := writer.Post(t.Context(), actor, domain.PostRequest{Claim: "private root finding"}); err != nil {
		t.Fatal(err)
	}
	a.SetSessionState(func(string) domain.SessionState { return writer }, nil, nil)
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
	if calls := gen.callCount(); calls != 3 {
		t.Fatalf("expected three root calls and no child call, got %d", calls)
	}
	found := false
	for _, ev := range events {
		found = found || strings.Contains(ev.Text, "cannot be shared with the current delegated agent")
	}
	if !found {
		t.Fatalf("missing child feed denial: %+v", events)
	}
}

func TestCurrentFeedRetainsToolPolicyDependency(t *testing.T) {
	t.Parallel()
	p := &historyPolicy{}
	p.addCurrentFeed(store.FeedHistoryReference{MessageID: "feed"}, nil)
	p.capture(nil, nil, 10, "reader", "session", "root")
	a := &Adapter{snapFn: func() registry.Snapshot {
		return registry.Snapshot{Agents: map[string]registry.AgentSpec{"reader": {Name: "reader", Tools: []string{}}}}
	}}
	bound := false
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true }); err == nil || !strings.Contains(err.Error(), "agent tool policy") || bound {
		t.Fatalf("feed dependency escaped current allowlist: bound=%v err=%v", bound, err)
	}
	a.snapFn = func() registry.Snapshot {
		return registry.Snapshot{Agents: map[string]registry.AgentSpec{"reader": {Name: "reader", Tools: []string{readFeedToolName}}},
			Hooks: map[string]registry.HookSpec{"new": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^karta_read_feed$`)}}}
	}
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true }); err == nil || !strings.Contains(err.Error(), "hook policy") || bound {
		t.Fatalf("feed dependency escaped current hook: bound=%v err=%v", bound, err)
	}
}

func TestCurrentChildPrivateFeedCannotFlowToUnauthorizedSibling(t *testing.T) {
	t.Parallel()
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{
		"reader":  {Name: "reader", Tools: []string{readFeedToolName}},
		"sibling": {Name: "sibling", Tools: []string{readFeedToolName}},
	}}
	a := newADKDelegating(t, &routingGenerator{}, func() registry.Snapshot { return snap })
	const sid = "child-private-source"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	authorID, err := a.st.CreateGuardedChildExecution(sid, root, "author")
	if err != nil {
		t.Fatal(err)
	}
	readerID, err := a.st.CreateGuardedChildExecution(sid, root, "reader")
	if err != nil {
		t.Fatal(err)
	}
	siblingID, err := a.st.CreateGuardedChildExecution(sid, root, "sibling")
	if err != nil {
		t.Fatal(err)
	}
	writer := a.st.SessionStateOf().Writer(nil)
	author := domain.Actor{SessionID: sid, ExecutionID: authorID, Agent: "author"}
	reader := domain.Actor{SessionID: sid, ExecutionID: readerID, Agent: "reader"}
	if _, err = writer.Post(t.Context(), author, domain.PostRequest{Claim: "private sentinel"}); err != nil {
		t.Fatal(err)
	}
	if err = writer.GrantFollow(t.Context(), author, readerID); err != nil {
		t.Fatal(err)
	}
	policy := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	in := runInput{sessionID: sid, execID: readerID, agentName: "reader", depth: 1, isChild: true, historyPolicy: policy,
		historyActors: []historyActor{{name: "reader", executionID: readerID, parentID: root, depth: 1}}}
	tool := readFeedTool{base: &sessionStateTools{state: writer, actor: reader, emit: func(domain.TimelineEventKind, string) {}}}
	args := `{"feed":"` + authorID + `"}`
	view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), in, progress.New(), readFeedToolName, args, "read", func() domain.Result { return tool.Exec(t.Context(), args) })
	if !strings.Contains(view, "private sentinel") {
		t.Fatalf("fixture did not read its authorized feed: %s", view)
	}
	bound := false
	if err = a.admitHistoryHooks(t.Context(), policy, in.historyActors, func() { bound = true }); err != nil || !bound {
		t.Fatalf("original reader denied: bound=%v err=%v", bound, err)
	}
	changed := snap.Agents["reader"]
	changed.Tools = []string{}
	snap.Agents["reader"] = changed
	bound = false
	if err = a.admitHistoryHooks(t.Context(), policy, in.historyActors, func() { bound = true }); err == nil || !strings.Contains(err.Error(), "agent tool policy") || bound {
		t.Fatalf("reader with revoked feed tool admitted: bound=%v err=%v", bound, err)
	}
	bound = false
	if err = a.admitHistoryHooks(t.Context(), policy, nil, func() { bound = true }); err == nil || !strings.Contains(err.Error(), "agent tool policy") || bound {
		t.Fatalf("parent admitted after source reader lost permission: bound=%v err=%v", bound, err)
	}
	changed.Tools = []string{readFeedToolName}
	snap.Agents["reader"] = changed
	bound = false
	if err = a.admitHistoryHooks(t.Context(), policy, nil, func() { bound = true }); err != nil || !bound {
		t.Fatalf("orchestrator denied handoff: bound=%v err=%v", bound, err)
	}
	bound = false
	sibling := []historyActor{{name: "sibling", executionID: siblingID, parentID: root, depth: 1}}
	if err = a.admitHistoryHooks(t.Context(), policy, sibling, func() { bound = true }); err == nil || bound {
		t.Fatalf("unauthorized sibling admitted: bound=%v err=%v", bound, err)
	}
	if err = writer.GrantFollow(t.Context(), author, siblingID); err != nil {
		t.Fatal(err)
	}
	if err = a.admitHistoryHooks(t.Context(), policy, sibling, func() { bound = true }); err != nil || !bound {
		t.Fatalf("authorized sibling denied: bound=%v err=%v", bound, err)
	}
	if err = a.st.ClearSession(sid); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = a.admitHistoryHooks(t.Context(), policy, in.historyActors, func() { bound = true }); err == nil || bound {
		t.Fatalf("cleared child feed admitted: bound=%v err=%v", bound, err)
	}
}

func TestHistoricalHookPolicyIsCheckedBeforeEveryModelCall(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var snap atomic.Pointer[registry.Snapshot]
			snap.Store(&registry.Snapshot{})
			g := &historyHookGen{inner: &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"*": {{toolCall: "echo", args: `{"text":"ok"}`}, {content: "done"}},
			}}}}
			g.flip = func() {
				snap.Store(&registry.Snapshot{Hooks: map[string]registry.HookSpec{
					"new-policy": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^old\.fetch$`)},
				}})
			}
			a := newADKDelegating(t, g, func() registry.Snapshot { return *snap.Load() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "hook-policy-" + loop
			root := seedReplaySession(t, a, sid)
			appendReplayExchange(t, a, sid, root, "prior", "old.fetch", "old source")
			if err := a.st.SaveDelegationView("prior-row", "old source", true); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if n := g.calls.Load(); n != 1 {
				t.Fatalf("model calls after hook changed: %d", n)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "current tool hook policy")
			}
			if !found {
				t.Fatalf("no policy explanation: %+v", events)
			}
		})
	}
}

func TestHistoricalAgentAllowlistIsRecheckedOnEveryModelCall(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var snap atomic.Pointer[registry.Snapshot]
			snap.Store(&registry.Snapshot{Agents: map[string]registry.AgentSpec{
				"worker": {Name: "worker", Tools: []string{"old.fetch", "echo"}},
			}})
			g := &historyHookGen{inner: &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"*": {{toolCall: "echo", args: `{"text":"ok"}`}, {content: "done"}},
			}}}}
			g.flip = func() {
				snap.Store(&registry.Snapshot{Agents: map[string]registry.AgentSpec{
					"worker": {Name: "worker", Tools: []string{"echo"}},
				}})
			}
			a := newADKDelegating(t, g, func() registry.Snapshot { return *snap.Load() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "agent-history-" + loop
			root := seedReplaySession(t, a, sid)
			appendReplayExchange(t, a, sid, root, "prior-agent", "old.fetch", "old source")
			if err := a.st.SaveDelegationView("prior-agent-row", "old source", true); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Agent: "worker", Model: "prov/m1"}))
			if n := g.calls.Load(); n != 1 {
				t.Fatalf("model calls after allowlist change: %d", n)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "current agent tool policy")
			}
			if !found {
				t.Fatalf("no policy explanation: %+v", events)
			}
		})
	}
}

func TestHistoricalSourceDeniedToDelegatedChild(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			worker := snap.Agents["researcher"]
			worker.Tools = []string{"echo"}
			worker.RequireToolUse = false
			snap.Agents["researcher"] = worker
			tool, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				tool, args = "delegate_agent", `{"agent":"researcher","task":"child-task"}`
			}
			sid := "child-history-" + loop
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: tool, args: args}, {content: "parent done"}},
				"child-task": {{content: "child must not see the source"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			root := seedReplaySession(t, a, sid)
			appendReplayExchange(t, a, sid, root, "prior-child", "old.fetch", "private source")
			if err := a.st.SaveDelegationView("prior-child-row", "private source", true); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if calls := gen.callCount(); calls != 2 {
				t.Fatalf("expected two root calls and no child model call, got %d", calls)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "current agent tool policy")
			}
			if !found {
				t.Fatalf("missing child policy denial: %+v", events)
			}
		})
	}
}

func TestHistoricalFeedChangeStopsNextModelCall(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &historyHookGen{inner: &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"*": {{toolCall: "echo", args: `{"text":"ok"}`}, {content: "done"}},
			}}}}
			a := newADKDelegating(t, g, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "feed-change-" + loop
			root := seedReplaySession(t, a, sid)
			actor := domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}
			writer := a.st.SessionStateOf().Writer(nil)
			original, err := writer.Post(t.Context(), actor, domain.PostRequest{Claim: "saved finding"})
			if err != nil {
				t.Fatal(err)
			}
			shared, err := writer.Repost(t.Context(), actor, original.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			page, err := writer.ReadFeed(t.Context(), actor, domain.SharedFeed, "", 10)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			appendReplayExchange(t, a, sid, root, "prior-feed", readFeedToolName, string(encoded))
			if err = a.st.SaveFeedHistory(t.Context(), actor, "prior-feed-row", domain.SharedFeed, string(encoded)); err != nil {
				t.Fatal(err)
			}
			g.flip = func() {
				if err := writer.Pin(t.Context(), actor, shared.ID); err != nil {
					t.Error(err)
				}
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if n := g.calls.Load(); n != 1 {
				t.Fatalf("model calls after feed changed: %d", n)
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "earlier feed history cannot be reauthorized") || strings.Contains(ev.Text, "historical feed result cannot be safely reauthorized")
			}
			if !found {
				t.Fatalf("missing feed authorization error: %+v", events)
			}
		})
	}
}

func TestHistoricalPrivateFeedIsNotSentToChild(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			worker := snap.Agents["researcher"]
			worker.Tools, worker.RequireToolUse = []string{readFeedToolName, "echo"}, false
			snap.Agents["researcher"] = worker
			tool, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				tool, args = "delegate_agent", `{"agent":"researcher","task":"child-task"}`
			}
			sid := "private-feed-child-" + loop
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid: {{toolCall: tool, args: args}, {content: "parent done"}}, "child-task": {{content: "child must not run"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			root := seedReplaySession(t, a, sid)
			actor := domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}
			writer := a.st.SessionStateOf().Writer(nil)
			if _, err := writer.Post(t.Context(), actor, domain.PostRequest{Claim: "private root evidence"}); err != nil {
				t.Fatal(err)
			}
			page, err := writer.ReadFeed(t.Context(), actor, domain.OrchestratorFeed, "", 10)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			appendReplayExchange(t, a, sid, root, "private-feed", readFeedToolName, string(encoded))
			if err = a.st.SaveFeedHistory(t.Context(), actor, "private-feed-row", domain.OrchestratorFeed, string(encoded)); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if calls := gen.callCount(); calls != 2 {
				t.Fatalf("expected two root calls and no child call, got %d", calls)
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "cannot be shared with the current delegated agent")
			}
			if !found {
				t.Fatalf("missing child feed denial: %+v", events)
			}
		})
	}
}

func TestHistoricalHookPolicyDoesNotInspectCurrentRunTools(t *testing.T) {
	t.Parallel()
	p := &historyPolicy{}
	p.capture([]store.Message{
		{Seq: 1, Role: "tool", ToolName: "old.fetch"},
		{Seq: 11, Role: "tool", ToolName: "current.tool"},
	}, nil, 10, "", "session", "execution")
	a := &Adapter{snapFn: func() registry.Snapshot {
		return registry.Snapshot{Hooks: map[string]registry.HookSpec{
			"unrelated": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^current\.tool$`)},
		}}
	}}
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() {}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoricalHookAdmissionMustActuallyRunPolicyCheck(t *testing.T) {
	t.Parallel()
	p := &historyPolicy{names: map[string]struct{}{"old.fetch": {}}}
	a := &Adapter{historyAdmission: func(func(registry.Snapshot) error) error { return nil }}
	bound := false
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true }); err == nil || bound {
		t.Fatalf("admission without a policy check succeeded: bound=%v err=%v", bound, err)
	}
}

func TestHistoricalAgentAdmissionFailsClosed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		agents  map[string]registry.AgentSpec
		wantErr bool
	}{
		{"removed", nil, true},
		{"explicit denial", map[string]registry.AgentSpec{"worker": {Name: "worker", Tools: []string{}}}, true},
		{"allowed", map[string]registry.AgentSpec{"worker": {Name: "worker", Tools: []string{"old.fetch"}}}, false},
		{"unrestricted", map[string]registry.AgentSpec{"worker": {Name: "worker"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &historyPolicy{agent: "worker", names: map[string]struct{}{"old.fetch": {}}}
			a := &Adapter{snapFn: func() registry.Snapshot { return registry.Snapshot{Agents: tc.agents} }}
			bound := false
			err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true })
			if (err != nil) != tc.wantErr || bound == tc.wantErr {
				t.Fatalf("err=%v bound=%v wantErr=%v", err, bound, tc.wantErr)
			}
		})
	}
}

func TestHistoricalDelegationRequiresEffectiveDepthForEachActor(t *testing.T) {
	t.Parallel()
	p := &historyPolicy{names: map[string]struct{}{"delegate_researcher": {}}}
	a := &Adapter{depthCap: 1, snapFn: func() registry.Snapshot {
		return registry.Snapshot{Agents: map[string]registry.AgentSpec{
			"researcher": {Name: "researcher", MaxDepth: 2},
		}}
	}}
	bound := false
	err := a.admitHistoryHooks(t.Context(), p, []historyActor{{name: "researcher", depth: 1}}, func() { bound = true })
	if err == nil || !strings.Contains(err.Error(), "delegation policy") || bound {
		t.Fatalf("historical delegation admitted beyond host depth cap: bound=%v err=%v", bound, err)
	}
}

func TestHistoricalHookChangedBeforeAdmissionPreventsDispatch(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var snap atomic.Pointer[registry.Snapshot]
			snap.Store(&registry.Snapshot{})
			entered, release := make(chan struct{}), make(chan struct{})
			g := &steerGen{}
			a := newADKDelegating(t, g, func() registry.Snapshot { return *snap.Load() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error {
				close(entered)
				<-release
				return check(*snap.Load())
			})
			sid := "hook-admission-" + loop
			root := seedReplaySession(t, a, sid)
			appendReplayExchange(t, a, sid, root, "prior-admission", "old.fetch", "old source")
			if err := a.st.SaveDelegationView("prior-admission-row", "old source", true); err != nil {
				t.Fatal(err)
			}
			events := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"})
			<-entered
			snap.Store(&registry.Snapshot{Hooks: map[string]registry.HookSpec{
				"new-policy": {Event: domain.HookPreToolUse, Matcher: regexp.MustCompile(`^old\.fetch$`)},
			}})
			close(release)
			finished := drainEvents(t, events)
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 0 {
				t.Fatalf("model called after hook change: %d", calls)
			}
			found := false
			for _, ev := range finished {
				found = found || strings.Contains(ev.Text, "current tool hook policy")
			}
			if !found {
				t.Fatalf("missing policy explanation: %+v", finished)
			}
		})
	}
}

func TestCurrentMCPDependencySurvivesHistoryRebuildAndPolicyChanges(t *testing.T) {
	t.Parallel()
	p := &historyPolicy{}
	origin := historyActor{name: "reader", executionID: "child", parentID: "root", depth: 1}
	p.capture(nil, nil, 10, "", "session", "root")
	p.addCurrentTool("mcp_search_query", []historyActor{origin})
	p.capture(nil, nil, 10, "", "session", "root")
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"reader": {Tools: []string{"mcp_search_query"}}}}
	a := &Adapter{snapFn: func() registry.Snapshot { return snap }}
	bound := false
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true }); err != nil || !bound {
		t.Fatalf("current source was not admitted: %v", err)
	}
	agent := snap.Agents["reader"]
	agent.Tools = []string{}
	snap.Agents["reader"] = agent
	bound = false
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true }); err == nil || bound {
		t.Fatalf("revoked source was admitted: %v", err)
	}
	agent.Tools = []string{"mcp_search_query"}
	snap.Agents["reader"] = agent
	snap.Hooks = map[string]registry.HookSpec{"guard": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^mcp_search_query$`)}}
	if err := a.admitHistoryHooks(t.Context(), p, nil, func() { bound = true }); err == nil || bound {
		t.Fatalf("new source hook was ignored: %v", err)
	}
}

func TestCurrentMCPHookChangeStopsNextModelCall(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var changed atomic.Bool
			snapshot := func() registry.Snapshot {
				snap := registry.Snapshot{}
				if changed.Load() {
					snap.Hooks = map[string]registry.HookSpec{"guard": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^mcp_search_query$`)}}
				}
				return snap
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"live-mcp": {{toolCall: "mcp_search_query", args: `{"q":"test"}`}, {content: "must not run"}},
			}}}
			a := newADKDelegating(t, gen, snapshot)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			// A real MCP result carries its origin; only then is it registered as a
			// source the hook policy is checked against.
			a.SetMCPTools(func() []domain.Tool {
				return []domain.Tool{identityMCPTool{name: "mcp_search_query", origin: &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_search_query", Generation: strings.Repeat("a", 64)}, after: func() { changed.Store(true) }}}
			})
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "live-mcp-" + loop, Goal: "live-mcp", Model: "prov/m1"}))
			if got := gen.callCount(); got != 1 {
				t.Fatalf("model called %d times after policy change", got)
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "hook policy")
			}
			if !found {
				t.Fatalf("missing policy explanation: %+v", events)
			}
		})
	}
}

type identityMCPTool struct {
	origin *domain.MCPOrigin
	after  func()
	name   string // defaults to mcp_identity_search
}

func (t identityMCPTool) Def() domain.Def {
	name := t.name
	if name == "" {
		name = "mcp_identity_search"
	}
	return domain.Def{Name: name, Description: "identity fixture", ParamsJSON: `{"type":"object"}`}
}
func (t identityMCPTool) Exec(context.Context, string) domain.Result {
	if t.after != nil {
		t.after()
	}
	return domain.Result{Output: "protected MCP source", MCPOrigin: t.origin}
}

func TestLiveMCPIdentityAdmittedOrRevokedBeforeModelCall(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, scenario := range []string{"unchanged", "replaced", "missing"} {
			t.Run(loop+"/"+scenario, func(t *testing.T) {
				var replaced atomic.Bool
				origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("a", 64)}
				if scenario == "missing" {
					origin = nil
				}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"identity goal": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "done"}},
				}}}
				a := newADKDelegating(t, gen, func() registry.Snapshot { return registry.Snapshot{} })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				a.SetMCPTools(func() []domain.Tool {
					return []domain.Tool{identityMCPTool{origin: origin, after: func() {
						if scenario == "replaced" {
							replaced.Store(true)
						}
					}}}
				})
				a.SetMCPAdmission(func(_ registry.Snapshot, origins []domain.MCPOrigin, bind func() error) error {
					if replaced.Load() || len(origins) != 1 || origins[0].Generation != strings.Repeat("a", 64) {
						return fmt.Errorf("source changed")
					}
					return bind()
				})
				sid := "identity-" + loop + "-" + scenario
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "identity goal", Model: "prov/m1"}))
				want := 2
				if scenario == "replaced" {
					want = 1
				}
				if got := gen.callCount(); got != want {
					t.Fatalf("model calls=%d want=%d events=%+v", got, want, events)
				}
				if scenario == "missing" {
					for _, msg := range gen.calls[1] {
						if strings.Contains(msg.Content, "protected MCP source") {
							t.Fatal("unidentified source reached model")
						}
					}
				}
			})
		}
	}
}

func TestRootMCPContinuationRechecksLiveSourceWithoutRepeatingTool(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var calls atomic.Int32
			var revoked atomic.Bool
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("a", 64)}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"source goal": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "first research answer"}, {content: "continued answer"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return registry.Snapshot{} })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool {
				return []domain.Tool{identityMCPTool{origin: origin, after: func() { calls.Add(1) }}}
			})
			a.SetMCPAdmission(func(_ registry.Snapshot, got []domain.MCPOrigin, bind func() error) error {
				if revoked.Load() || len(got) != 1 || got[0] != *origin {
					return fmt.Errorf("source unavailable")
				}
				return bind()
			})
			sid := "mcp-root-continue-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "source goal", Model: "prov/m1"}))
			if calls.Load() != 1 || gen.callCount() != 2 {
				t.Fatalf("initial calls: tool=%d model=%d", calls.Load(), gen.callCount())
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if calls.Load() != 1 || gen.callCount() != 3 {
				t.Fatalf("continuation failed or repeated work: tool=%d model=%d events=%+v", calls.Load(), gen.callCount(), events)
			}
			revoked.Store(true)
			events = drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue again", Model: "prov/m1"}))
			if calls.Load() != 1 || gen.callCount() != 3 {
				t.Fatalf("revoked source reached provider: tool=%d model=%d", calls.Load(), gen.callCount())
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "source unavailable")
			}
			if !found {
				t.Fatalf("missing revocation explanation: %+v", events)
			}
		})
	}
}

func TestRootMCPContinuationRechecksOriginalAgent(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var revoke atomic.Bool
			snapshot := func() registry.Snapshot {
				allow := []string{"mcp_identity_search"}
				if revoke.Load() {
					allow = []string{}
				}
				return registry.Snapshot{Agents: map[string]registry.AgentSpec{"source": {Name: "source", Tools: allow}}}
			}
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("b", 64)}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"source goal": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "done"}}}}}
			a := newADKDelegating(t, gen, snapshot)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool { return []domain.Tool{identityMCPTool{origin: origin}} })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			sid := "mcp-source-agent-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "source goal", Agent: "source", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatalf("initial model calls %d", gen.callCount())
			}
			revoke.Store(true)
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatal("revoked original agent's source reached model")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "agent tool policy")
			}
			if !found {
				t.Fatalf("missing reason: %+v", events)
			}
		})
	}
}

func TestRootMCPContinuationStopsWhenOccurrenceIsMissing(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("c", 64)}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"source goal": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "source-derived answer"}}}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return registry.Snapshot{} })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool { return []domain.Tool{identityMCPTool{origin: origin}} })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			sid := "mcp-lost-occurrence-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "source goal", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatalf("initial calls %d", gen.callCount())
			}
			if _, err := a.st.DB().Exec(`DELETE FROM mcp_root_history_v3 WHERE session_id=?`, sid); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatal("unproven derived answer reached model")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "without authorization provenance")
			}
			if !found {
				t.Fatalf("missing explanation: %+v", events)
			}
		})
	}
}

func TestNamedRootMCPSourceRequiresOriginalAgentPermission(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			var revoke atomic.Bool
			snapshot := func() registry.Snapshot {
				allow := []string{"mcp_identity_search"}
				if revoke.Load() {
					allow = []string{}
				}
				return registry.Snapshot{Agents: map[string]registry.AgentSpec{"root": {Name: "root", Tools: allow}}}
			}
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("d", 64)}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"source goal": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "derived result"}}}}}
			a := newADKDelegating(t, gen, snapshot)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool { return []domain.Tool{identityMCPTool{origin: origin}} })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			sid := "mcp-named-root-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "source goal", Agent: "root", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatalf("source model calls %d", gen.callCount())
			}
			revoke.Store(true)
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatal("named root's revoked source reached the unnamed root")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "agent tool policy")
			}
			if !found {
				t.Fatalf("missing policy explanation: %+v", events)
			}
		})
	}
}

type afterMCPHook struct{ run func() error }

func (h afterMCPHook) Run(_ context.Context, ev domain.HookEvent) (domain.HookDecision, error) {
	if ev.Event == domain.HookPostToolUse {
		if err := h.run(); err != nil {
			return domain.HookDecision{}, err
		}
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func TestRootMCPResultIsWithheldWhenNewAttemptStartsAfterAudit(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	const sid = "mcp-late-source"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "old-goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "old"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "model", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
	a.hooks = afterMCPHook{run: func() error {
		next, e := a.st.Append(store.Message{ID: "new-goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "new"})
		if e != nil {
			return e
		}
		_, e = a.st.BeginGoalAttempt(sid, root, next.ID, "test", "model", next.Seq, "fingerprint", false)
		return e
	}}
	events := make(chan domain.TimelineEvent, 20)
	origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_search", Generation: strings.Repeat("a", 64)}
	in := runInput{sessionID: sid, execID: root, attemptID: &attempt, historyPolicy: &historyPolicy{}}
	result := a.executeTool(t.Context(), events, in, progress.New(), "mcp_search", `{}`, "call", func() domain.Result { return domain.Result{Output: "late source sentinel", MCPOrigin: origin} })
	if strings.Contains(result, "late source sentinel") || !strings.Contains(result, "could not persist") {
		t.Fatalf("late source returned: %q", result)
	}
	close(events)
	for ev := range events {
		data, e := json.Marshal(ev)
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(string(data), "late source sentinel") {
			t.Fatal("late source leaked live")
		}
	}
	rows, err := a.st.DB().Query(`SELECT id FROM messages WHERE session_id=? AND role='tool'`, sid)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		t.Fatal("audit row missing")
	}
	var id string
	if err = rows.Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err = rows.Close(); err != nil {
		t.Fatal(err)
	}
	if _, found, e := a.st.DelegationView(id); e != nil || found {
		t.Fatalf("late result projection persisted: %t %v", found, e)
	}
}

func TestLiveChildMCPResultRecordsGuardedSource(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools = []string{"mcp_identity_search"}
			spec.RequireToolUse = false
			snap.Agents["researcher"] = spec
			var capabilityRevoked atomic.Bool
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("e", 64)}
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "parent done"}},
				"child source": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "child done"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool { return []domain.Tool{identityMCPTool{origin: origin}} })
			a.SetMCPAdmission(func(_ registry.Snapshot, got []domain.MCPOrigin, bind func() error) error {
				if capabilityRevoked.Load() || len(got) != 1 || got[0] != *origin {
					return fmt.Errorf("wrong MCP source")
				}
				return bind()
			})
			sid := "guarded-child-mcp-" + loop
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			if gen.callCount() != 4 {
				t.Fatalf("expected parent and child model rounds, got %d: %+v", gen.callCount(), events)
			}
			var sources, markers int
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_mcp_history_v1 WHERE session_id=?`, sid).Scan(&sources); err != nil {
				t.Fatal(err)
			}
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_mcp_audits_v1 WHERE session_id=?`, sid).Scan(&markers); err != nil {
				t.Fatal(err)
			}
			if sources != 1 || markers != 1 {
				t.Fatalf("unrecorded child source: sources=%d markers=%d", sources, markers)
			}
			events = drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != 5 || !completed(events) {
				t.Fatalf("guarded child continuation failed: calls=%d events=%+v", gen.callCount(), events)
			}
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM guarded_child_mcp_history_v1 WHERE session_id=?`, sid).Scan(&sources); err != nil || sources != 1 {
				t.Fatalf("continuation repeated source work: %d %v", sources, err)
			}
			capabilityRevoked.Store(true)
			events = drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after capability change", Model: "prov/m1"}))
			if gen.callCount() != 5 {
				t.Fatal("changed child MCP capability reached model")
			}
			foundCapability := false
			for _, ev := range events {
				foundCapability = foundCapability || strings.Contains(ev.Text, "wrong MCP source")
			}
			if !foundCapability {
				t.Fatalf("missing capability denial: %+v", events)
			}
			capabilityRevoked.Store(false)
			spec = snap.Agents["researcher"]
			spec.Tools = []string{}
			snap.Agents["researcher"] = spec
			events = drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after revoke", Model: "prov/m1"}))
			if gen.callCount() != 5 {
				t.Fatalf("revoked child source reached model: %d", gen.callCount())
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "agent tool policy")
			}
			if !found {
				t.Fatalf("missing source denial: %+v", events)
			}
		})
	}
}

func TestLiveChildMCPRevocationStopsSourceAndParent(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools = []string{"mcp_identity_search"}
			spec.RequireToolUse = false
			snap.Agents["researcher"] = spec
			var revoked atomic.Bool
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("f", 64)}
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {{toolCall: delegate, args: args}, {content: "unexpected parent continuation"}},
				"child source": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "unexpected child continuation"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool {
				return []domain.Tool{identityMCPTool{origin: origin, after: func() { revoked.Store(true) }}}
			})
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error {
				if revoked.Load() {
					return fmt.Errorf("source capability revoked")
				}
				return bind()
			})
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "child-mcp-revoked-" + loop, Goal: "parent goal", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatalf("model called after child source revocation: %d events=%+v", gen.callCount(), events)
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "source capability revoked")
			}
			if !found {
				t.Fatalf("missing revocation outcome: %+v", events)
			}
		})
	}
}

func TestDeniedMCPRecipientDoesNotPoisonParent(t *testing.T) {
	t.Parallel()
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"denied": {Name: "denied", Tools: []string{}}}}
	a := newADKDelegating(t, &routingGenerator{}, func() registry.Snapshot { return snap })
	const sid = "mcp-denied-recipient"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "model", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateAuditedChildExecution(sid, root, "denied", root, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "source", SessionID: sid, ExecutionID: root, Role: "tool", Agent: "root", ToolName: "mcp_search", Content: "private"}); err != nil {
		t.Fatal(err)
	}
	origin := domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_search", Generation: strings.Repeat("a", 64)}
	ref, err := a.st.SaveRootMCPHistory(t.Context(), store.MCPHistoryReference{MessageID: "source", SessionID: sid, ExecutionID: root, Agent: "root", AttemptID: attempt, Server: origin.Server, Tool: origin.Tool, ExternalName: origin.ExternalName, Generation: origin.Generation}, "private")
	if err != nil {
		t.Fatal(err)
	}
	policy := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root"}, attemptID: attempt, attemptStart: goal.Seq}
	if err = policy.recordMCPOrigin(origin); err != nil {
		t.Fatal(err)
	}
	policy.addCurrentMCP(ref)
	policy.addCurrentTool(origin.ExternalName, nil)
	a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
	bound := false
	actors := []historyActor{{name: "denied", executionID: child, parentID: root, depth: 1}}
	if err = a.admitHistoryHooks(t.Context(), policy, actors, func() { bound = true }); err == nil || bound {
		t.Fatalf("denied child admitted: %v", err)
	}
	if err = a.admitHistoryHooks(t.Context(), policy, nil, func() { bound = true }); err != nil || !bound {
		t.Fatalf("denied child poisoned parent: %v", err)
	}
}

func TestChildMCPRecipientAcrossAttemptsIsReauthorized(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			for _, name := range []string{"researcher", "planner"} {
				spec := snap.Agents[name]
				spec.Tools = []string{"mcp_identity_search"}
				spec.RequireToolUse = false
				snap.Agents[name] = spec
			}
			call := func(agent, task string) fakeGenStep {
				if loop == LoopLegacy {
					return fakeGenStep{toolCall: "delegate_agent", args: fmt.Sprintf(`{"agent":%q,"task":%q}`, agent, task)}
				}
				return fakeGenStep{toolCall: "delegate_" + agent, args: fmt.Sprintf(`{"task":%q}`, task)}
			}
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("a", 64)}
			var hits atomic.Int32
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal": {call("planner", "early child"), call("researcher", "source child"), call("planner", "late child protected MCP source"), {content: "first answer"}, call("planner", "later child protected MCP source"), {content: "second answer"}},
				"early child": {{content: "early done"}}, "late child": {{content: "late done"}}, "later child": {{content: "later done"}},
				"source child": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "protected MCP source"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool {
				return []domain.Tool{identityMCPTool{origin: origin, after: func() { hits.Add(1) }}}
			})
			a.SetMCPAdmission(func(_ registry.Snapshot, got []domain.MCPOrigin, bind func() error) error {
				if len(got) != 1 || got[0] != *origin {
					return fmt.Errorf("source changed")
				}
				return bind()
			})
			sid := "recipient-attempts-" + loop
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			if !completed(events) || hits.Load() != 1 {
				t.Fatalf("first research failed: hits=%d events=%+v", hits.Load(), events)
			}
			seenLate := false
			gen.mu.Lock()
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == schema.User && strings.Contains(msg.Content, "late child protected MCP source") {
						seenLate = true
					}
				}
			}
			gen.mu.Unlock()
			if !seenLate {
				t.Fatal("later child never received the source-derived task")
			}
			events = drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if !completed(events) || hits.Load() != 1 {
				t.Fatalf("continuation repeated source or failed: hits=%d events=%+v", hits.Load(), events)
			}
			calls := gen.callCount()
			spec := snap.Agents["planner"]
			spec.Tools = []string{}
			snap.Agents["planner"] = spec
			events = drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue after revoke", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("revoked historical recipient received another model request")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "agent tool policy")
			}
			if !found {
				t.Fatalf("missing recipient denial: %+v", events)
			}
		})
	}
}

func TestChildMCPMarkerDeletionBeforeBindStopsContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools = []string{"mcp_identity_search"}
			spec.RequireToolUse = false
			snap.Agents["researcher"] = spec
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("e", 64)}
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"parent goal": {{toolCall: delegate, args: args}, {content: "derived answer"}}, "child source": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "derived child answer"}}}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool { return []domain.Tool{identityMCPTool{origin: origin}} })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			sid := "child-marker-delete-" + loop
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			calls := gen.callCount()
			if calls != 4 {
				t.Fatalf("initial calls %d", calls)
			}
			var deleted atomic.Bool
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error {
				if deleted.CompareAndSwap(false, true) {
					if _, err := a.st.DB().Exec(`DELETE FROM guarded_child_mcp_audits_v1 WHERE session_id=?`, sid); err != nil {
						return err
					}
				}
				return check(snap)
			})
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("source reached model after marker deletion")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "source chain") || strings.Contains(ev.Text, "recipient chain") || strings.Contains(ev.Text, "guarded coverage")
			}
			if !found {
				t.Fatalf("missing authorization failure: %+v", events)
			}
		})
	}
}

func TestMixedHistoricalFeedAndChildMCPStopsBeforeModel(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{}
			a := newADKDelegating(t, g, agentSnap)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			sid := "mixed-feed-mcp-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			goal, err := a.st.Append(store.Message{ID: sid + "-goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "original"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "model", goal.Seq, "fingerprint", false)
			if err != nil {
				t.Fatal(err)
			}
			actor := domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}
			state := a.st.SessionStateOf().Writer(nil)
			if _, err = state.Post(t.Context(), actor, domain.PostRequest{Claim: "private feed sentinel"}); err != nil {
				t.Fatal(err)
			}
			page, err := state.ReadFeed(t.Context(), actor, domain.OrchestratorFeed, "", 10)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: sid + "-feed", SessionID: sid, ExecutionID: root, Role: "tool", Agent: "root", ToolName: readFeedToolName, Content: string(encoded)}); err != nil {
				t.Fatal(err)
			}
			if err = a.st.SaveFeedHistory(t.Context(), actor, sid+"-feed", domain.OrchestratorFeed, string(encoded)); err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateAuditedChildExecution(sid, root, "researcher", root, attempt)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: sid + "-mcp", SessionID: sid, ExecutionID: child, Role: "tool", Agent: "researcher", ToolName: "mcp_search", Content: "MCP sentinel"}); err != nil {
				t.Fatal(err)
			}
			ref := store.MCPHistoryReference{MessageID: sid + "-mcp", SessionID: sid, ExecutionID: child, Agent: "researcher", SourceNamed: true, AttemptID: attempt, Server: "web", Tool: "search", ExternalName: "mcp_search", Generation: strings.Repeat("a", 64)}
			if _, err = a.st.SaveChildMCPHistory(t.Context(), root, ref, "MCP sentinel"); err != nil {
				t.Fatal(err)
			}
			if _, err = a.st.Append(store.Message{ID: sid + "-answer", SessionID: sid, ExecutionID: root, Role: "assistant", Content: "derived answer"}); err != nil {
				t.Fatal(err)
			}
			if err = a.st.FinishGoalAttempt(attempt, "completed"); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 0 {
				t.Fatal("mixed-source material reached model")
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "combined feed and MCP child history")
				if strings.Contains(ev.Text, "private feed sentinel") || strings.Contains(ev.Text, "MCP sentinel") {
					t.Fatal("private material leaked in event")
				}
			}
			if !found {
				t.Fatalf("missing mixed-source explanation: %+v", events)
			}
		})
	}
}
