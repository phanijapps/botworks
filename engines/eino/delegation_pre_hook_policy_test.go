package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

type revokeOnChildAnswer struct {
	*routingGenerator
	revoked       *atomic.Bool
	sawSource     *atomic.Bool
	parentLeak    *atomic.Bool
	parentResumed *atomic.Bool
	parentCalls   *atomic.Int32
}

func (g *revokeOnChildAnswer) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	for _, message := range messages {
		if message.Role == schema.User {
			if strings.HasPrefix(message.Content, "delegate") {
				g.parentCalls.Add(1)
			}
			break
		}
	}
	for _, message := range messages {
		if message.Role == schema.Tool && message.ToolName == "delegate_agent" {
			g.parentResumed.Store(true)
			if strings.Contains(message.Content, "CHILD-SECRET") {
				g.parentLeak.Store(true)
			}
		}
	}
	result, err := g.routingGenerator.Generate(ctx, messages, opts...)
	if err == nil && result != nil && result.Content == "CHILD-SECRET" {
		for _, message := range messages {
			if message.Role == schema.Tool && message.Content == "CHILD-SECRET" {
				g.sawSource.Store(true)
			}
		}
		g.revoked.Store(true)
	}
	return result, err
}

type observeDelegationHook struct{ seen, leaked *atomic.Bool }

func (h observeDelegationHook) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookPostToolUse && event.ToolName == "delegate_agent" {
		h.seen.Store(true)
		payload, _ := json.Marshal(event.Payload)
		if strings.Contains(string(payload), "CHILD-SECRET") {
			h.leaked.Store(true)
		}
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func TestLiveDelegationWithholdsGenericResultAfterRevocation(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			var revoked, sawSource, hookSeen, hookLeak, parentResumed, parentLeak atomic.Bool
			var parentCalls atomic.Int32
			snapshot := func() registry.Snapshot {
				allowed := []string{"custom_lookup"}
				if revoked.Load() {
					allowed = []string{}
				}
				snap := agentSnap()
				spec := snap.Agents["researcher"]
				spec.Tools = allowed
				snap.Agents["researcher"] = spec
				return snap
			}
			gen := &revokeOnChildAnswer{routingGenerator: &routingGenerator{scripts: map[string][]fakeGenStep{
				"delegate":   {{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"child-task research"}`}, {content: "done"}},
				"child-task": {{toolCall: "custom_lookup", args: `{"q":"source"}`}, {content: "CHILD-SECRET"}},
			}}, revoked: &revoked, sawSource: &sawSource, parentResumed: &parentResumed, parentLeak: &parentLeak, parentCalls: &parentCalls}
			a := newDelegatingAdapter(t, gen, snapshot)
			a.toolProv = &liveProvider{ts: []domain.Tool{fnTool{name: "custom_lookup", fn: func(string) string { return "CHILD-SECRET" }}}}
			a.hooks = observeDelegationHook{seen: &hookSeen, leaked: &hookLeak}
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "live-generic-revocation", Goal: "delegate", Model: "prov/m1"}))
			if !revoked.Load() {
				t.Fatalf("fixture did not revoke during child inference: %+v", events)
			}
			if !sawSource.Load() || hookSeen.Load() || hookLeak.Load() {
				t.Fatalf("source/hook coverage: source=%t hook=%t leaked=%t", sawSource.Load(), hookSeen.Load(), hookLeak.Load())
			}
			if parentCalls.Load() != 1 || parentResumed.Load() || parentLeak.Load() {
				t.Fatalf("parent model was invoked after source revocation: calls=%d resumed=%t leaked=%t", parentCalls.Load(), parentResumed.Load(), parentLeak.Load())
			}
			for _, event := range events {
				if event.ExecutionID == "exec-root-live-generic-revocation" {
					data, err := json.Marshal(event)
					if err != nil || strings.Contains(string(data), "CHILD-SECRET") {
						t.Fatalf("secret reached parent event: %s %v", data, err)
					}
				}
			}
			denied := false
			for _, row := range toolRows(t, a, "live-generic-revocation") {
				if row.ExecutionID == "exec-root-live-generic-revocation" && strings.Contains(row.Content, "CHILD-SECRET") {
					t.Fatal("secret reached parent transcript")
				}
				if row.ExecutionID == "exec-root-live-generic-revocation" && strings.Contains(row.Content, "authorization changed") {
					denied = true
				}
			}
			if !denied {
				t.Fatal("parent did not receive the fixed refusal")
			}
		})
	}
}

func TestGenericChildFailureRetainsToolDependency(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, agentSnap)
	const sid = "generic-child-failure"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateGuardedChildExecution(sid, root, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	actor := historyActor{name: "researcher", executionID: child, parentID: root, depth: 1}
	in := runInput{sessionID: sid, execID: child, agentName: "researcher", depth: 1, isChild: true, historyPolicy: p, historyActors: []historyActor{actor}}
	view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), in, progress.New(), "custom_lookup", `{}`, "failure", func() domain.Result {
		return domain.Result{Err: errors.New("source-specific failure")}
	})
	if !strings.Contains(view, "source-specific failure") {
		t.Fatalf("fixture did not deliver failure: %q", view)
	}
	p.mu.RLock()
	_, tracked := p.currentTools["custom_lookup"]
	p.mu.RUnlock()
	if !tracked {
		t.Fatal("source-bearing error did not retain the tool dependency")
	}
}

func TestFailedNativeChildRetainsToolDependency(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, agentSnap)
	const sid = "native-child-failure"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateGuardedChildExecution(sid, root, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	actor := historyActor{name: "researcher", executionID: child, parentID: root, depth: 1}
	in := runInput{sessionID: sid, execID: child, agentName: "researcher", depth: 1, isChild: true, historyPolicy: p, historyActors: []historyActor{actor}}
	view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), in, progress.New(), "karta_fetch_url", `{}`, "failure", func() domain.Result {
		return domain.Result{NativeFetch: true, Err: errors.New("source-specific failure")}
	})
	if !strings.Contains(view, "source-specific failure") {
		t.Fatalf("fixture did not deliver failure: %q", view)
	}
	p.mu.RLock()
	_, tracked := p.currentTools["karta_fetch_url"]
	p.mu.RUnlock()
	if !tracked {
		t.Fatal("source-bearing failure did not retain the tool dependency")
	}
}

func TestNativeChildFallbackRetainsToolDependency(t *testing.T) {
	for _, withTimestamp := range []bool{false, true} {
		t.Run(fmt.Sprintf("timestamp_%t", withTimestamp), func(t *testing.T) {
			t.Parallel()
			snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", Tools: []string{"karta_fetch_url"}}}}
			a := newADKDelegating(t, &routingGenerator{}, func() registry.Snapshot { return snap })
			a.mcpAdmission = nil // The native source then uses generic persistence.
			sid := fmt.Sprintf("native-fallback-%t", withTimestamp)
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			child, err := a.st.CreateGuardedChildExecution(sid, root, "researcher")
			if err != nil {
				t.Fatal(err)
			}
			p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
			actor := historyActor{name: "researcher", executionID: child, parentID: root, depth: 1}
			in := runInput{sessionID: sid, execID: child, agentName: "researcher", depth: 1, isChild: true, historyPolicy: p, historyActors: []historyActor{actor}}
			const secret = "FALLBACK-SECRET"
			result := domain.Result{NativeFetch: true, Output: secret}
			if withTimestamp {
				result.SourceFetchedAt = time.Now()
			}
			view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), in, progress.New(), "karta_fetch_url", `{}`, "source", func() domain.Result { return result })
			if view != secret {
				t.Fatalf("fixture did not deliver source: %q", view)
			}
			p.mu.RLock()
			_, tracked := p.currentTools["karta_fetch_url"]
			p.mu.RUnlock()
			if !tracked {
				t.Fatal("fallback source did not retain the tool dependency")
			}
			spec := snap.Agents["researcher"]
			spec.Tools = []string{}
			snap.Agents["researcher"] = spec
			a.hooks = echoAllowHook{}
			parent := runInput{sessionID: sid, execID: root, historyPolicy: p}
			fold := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), parent, progress.New(), "delegate_researcher", `{}`, "delegate", func() domain.Result {
				return domain.Result{Output: secret, Delegation: &domain.DelegationResult{BodyBytes: len(secret), Status: "completed"}}
			})
			if strings.Contains(fold, secret) || !strings.Contains(fold, "authorization changed") {
				t.Fatalf("revoked fallback source reached parent: %q", fold)
			}
		})
	}
}

func TestDelegationRechecksRecordedPolicyBeforeParentHook(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", Tools: []string{"read"}}}}
			a := newADKDelegating(t, &routingGenerator{}, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "pre-hook-" + loop
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}, agent: "researcher", names: map[string]struct{}{"read": {}}}
			in := runInput{sessionID: sid, execID: root, historyPolicy: p}
			a.hooks = echoAllowHook{}
			events := make(chan domain.TimelineEvent, 32)
			const secret = "PRIVATE-DELEGATED-SOURCE"
			result := a.executeTool(t.Context(), events, in, progress.New(), "delegate_researcher", `{}`, "call", func() domain.Result {
				spec := snap.Agents["researcher"]
				spec.Tools = []string{}
				snap.Agents["researcher"] = spec
				return domain.Result{Output: secret, Delegation: &domain.DelegationResult{BodyBytes: len(secret), Status: "completed"}}
			})
			if strings.Contains(result, secret) || !strings.Contains(result, "authorization changed") {
				t.Fatalf("unsafe result: %q", result)
			}
			close(events)
			for event := range events {
				data, err := json.Marshal(event)
				if err != nil || strings.Contains(string(data), secret) {
					t.Fatalf("secret reached hook/event: %s %v", data, err)
				}
			}
			for _, row := range toolRows(t, a, sid) {
				if strings.Contains(row.Content, secret) {
					t.Fatal("secret reached parent tool transcript")
				}
			}
		})
	}
}

func TestDelegationWithholdsGenericChildResultAfterToolRevocation(t *testing.T) {
	t.Parallel()
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", Tools: []string{"custom_lookup"}}}}
	a := newADKDelegating(t, &routingGenerator{}, func() registry.Snapshot { return snap })
	const sid, secret = "pre-hook-generic-revocation", "PRIVATE-GENERIC-SOURCE"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.st.CreateGuardedChildExecution(sid, root, "researcher")
	if err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	actor := historyActor{name: "researcher", executionID: child, parentID: root, depth: 1}
	childIn := runInput{sessionID: sid, execID: child, agentName: "researcher", depth: 1, isChild: true, historyPolicy: p, historyActors: []historyActor{actor}}
	result := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), childIn, progress.New(), "custom_lookup", `{}`, "source", func() domain.Result { return domain.Result{Output: secret} })
	if result != secret {
		t.Fatalf("child did not receive source: %q", result)
	}
	spec := snap.Agents["researcher"]
	spec.Tools = []string{}
	snap.Agents["researcher"] = spec
	a.hooks = echoAllowHook{}
	events := make(chan domain.TimelineEvent, 16)
	parent := runInput{sessionID: sid, execID: root, historyPolicy: p}
	result = a.executeTool(t.Context(), events, parent, progress.New(), "delegate_researcher", `{}`, "delegate", func() domain.Result {
		return domain.Result{Output: secret, Delegation: &domain.DelegationResult{BodyBytes: len(secret), Status: "completed"}}
	})
	if strings.Contains(result, secret) || !strings.Contains(result, "authorization changed") {
		t.Fatalf("revoked source reached parent: %q", result)
	}
	close(events)
	for event := range events {
		data, err := json.Marshal(event)
		if err != nil || strings.Contains(string(data), secret) {
			t.Fatalf("revoked source reached parent hook/event: %s %v", data, err)
		}
	}
	for _, row := range toolRows(t, a, sid) {
		if row.ExecutionID == root && strings.Contains(row.Content, secret) {
			t.Fatal("revoked source reached parent transcript")
		}
	}
}

func TestDelegationWithholdsFeedAfterSourceAccessRevoked(t *testing.T) {
	t.Parallel()
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"reader": {Name: "reader", Tools: []string{readFeedToolName}}}}
	a := newADKDelegating(t, &routingGenerator{}, func() registry.Snapshot { return snap })
	const sid, secret = "pre-hook-feed-revocation", "PRIVATE-FEED-SENTINEL"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	author, err := a.st.CreateGuardedChildExecution(sid, root, "author")
	if err != nil {
		t.Fatal(err)
	}
	readerID, err := a.st.CreateGuardedChildExecution(sid, root, "reader")
	if err != nil {
		t.Fatal(err)
	}
	writer := a.st.SessionStateOf().Writer(nil)
	authorActor := domain.Actor{SessionID: sid, ExecutionID: author, Agent: "author"}
	readerActor := domain.Actor{SessionID: sid, ExecutionID: readerID, Agent: "reader"}
	if _, err = writer.Post(t.Context(), authorActor, domain.PostRequest{Claim: secret}); err != nil {
		t.Fatal(err)
	}
	if err = writer.GrantFollow(t.Context(), authorActor, readerID); err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}}
	readerIn := runInput{sessionID: sid, execID: readerID, agentName: "reader", depth: 1, isChild: true, historyPolicy: p, historyActors: []historyActor{{name: "reader", executionID: readerID, parentID: root, depth: 1}}}
	feed := readFeedTool{base: &sessionStateTools{state: writer, actor: readerActor, emit: func(domain.TimelineEventKind, string) {}}}
	args := `{"feed":"` + author + `"}`
	view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), readerIn, progress.New(), readFeedToolName, args, "read", func() domain.Result { return feed.Exec(t.Context(), args) })
	if !strings.Contains(view, secret) {
		t.Fatal("fixture did not load the authorized source")
	}
	a.hooks = echoAllowHook{}
	parent := runInput{sessionID: sid, execID: root, historyPolicy: p}
	events := make(chan domain.TimelineEvent, 32)
	result := a.executeTool(t.Context(), events, parent, progress.New(), "delegate_reader", `{}`, "call", func() domain.Result {
		if _, err := a.st.DB().Exec(`DELETE FROM follows WHERE session_id=? AND follower_execution_id=? AND feed=?`, sid, readerID, author); err != nil {
			t.Error(err)
		}
		return domain.Result{Output: secret, Delegation: &domain.DelegationResult{BodyBytes: len(secret), Status: "completed"}}
	})
	if strings.Contains(result, secret) || !strings.Contains(result, "authorization changed") {
		t.Fatalf("unsafe result: %q", result)
	}
	close(events)
	for event := range events {
		data, err := json.Marshal(event)
		if err != nil || strings.Contains(string(data), secret) {
			t.Fatalf("secret reached parent hook/event: %s %v", data, err)
		}
	}
	for _, row := range toolRows(t, a, sid) {
		if row.ExecutionID == root && strings.Contains(row.Content, secret) {
			t.Fatal("secret reached parent transcript")
		}
	}
}

func TestDelegationWithoutHistoryPolicyIsWithheldBeforeHook(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, agentSnap)
	const sid, secret = "pre-hook-missing-policy", "PRIVATE-NO-POLICY"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	a.hooks = echoAllowHook{}
	events := make(chan domain.TimelineEvent, 32)
	result := a.executeTool(t.Context(), events, runInput{sessionID: sid, execID: root}, progress.New(), "delegate_researcher", `{}`, "call", func() domain.Result {
		return domain.Result{Output: secret, Delegation: &domain.DelegationResult{BodyBytes: len(secret), Status: "completed"}}
	})
	if strings.Contains(result, secret) || !strings.Contains(result, "authorization changed") {
		t.Fatalf("unsafe result: %q", result)
	}
	close(events)
	for event := range events {
		data, err := json.Marshal(event)
		if err != nil || strings.Contains(string(data), secret) {
			t.Fatalf("secret reached parent hook/event: %s %v", data, err)
		}
	}
	for _, row := range toolRows(t, a, sid) {
		if strings.Contains(row.Content, secret) {
			t.Fatal("secret reached parent transcript")
		}
	}
}
