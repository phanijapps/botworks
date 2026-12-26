package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

type feedHandoffGenerator struct {
	mu                                sync.Mutex
	st                                *store.Store
	state                             domain.SessionState
	session                           string
	rootCalls, sourceCalls, sinkCalls int
	rootSawSentinel                   bool
}

func (g *feedHandoffGenerator) Generate(ctx context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	marker := ""
	for _, message := range messages {
		if message.Role == schema.User {
			marker = message.Content
			break
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if strings.HasPrefix(marker, "sink-child") {
		g.sinkCalls++
		return &schema.Message{Role: schema.Assistant, Content: "unexpected sink"}, nil
	}
	call := func(name, args string) *schema.Message {
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: fmt.Sprintf("call-%s-%d", name, g.rootCalls+g.sourceCalls), Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}}}
	}
	switch marker {
	case g.session:
		g.rootCalls++
		switch g.rootCalls {
		case 1:
			return call("delegate_researcher", `{"task":"source-child"}`), nil
		case 2:
			for _, message := range messages {
				g.rootSawSentinel = g.rootSawSentinel || strings.Contains(message.Content, "private handoff sentinel")
			}
			if !g.rootSawSentinel {
				return nil, fmt.Errorf("root did not receive source handoff")
			}
			return call("delegate_planner", `{"task":"sink-child private handoff sentinel"}`), nil
		default:
			return &schema.Message{Role: schema.Assistant, Content: "parent done"}, nil
		}
	case "source-child":
		g.sourceCalls++
		if g.sourceCalls > 1 {
			return &schema.Message{Role: schema.Assistant, Content: "private handoff sentinel"}, nil
		}
		ids, err := store.QueryChildExecutions(g.st, g.session)
		if err != nil {
			return nil, err
		}
		var id string
		for _, candidate := range ids {
			if strings.HasPrefix(candidate, "exec-child-researcher-") {
				id = candidate
				break
			}
		}
		if id == "" {
			return nil, fmt.Errorf("source execution missing")
		}
		actor := domain.Actor{SessionID: g.session, ExecutionID: id, Agent: "researcher"}
		if _, err := g.state.Post(ctx, actor, domain.PostRequest{Claim: "private handoff sentinel"}); err != nil {
			return nil, err
		}
		args, err := json.Marshal(map[string]string{"feed": id})
		if err != nil {
			return nil, err
		}
		return call(readFeedToolName, string(args)), nil
	default:
		return nil, fmt.Errorf("unexpected model marker")
	}
}

func TestChildPrivateFeedHandoffCannotReachUnfollowedSibling(t *testing.T) {
	t.Parallel()
	const sid = "private-child-handoff"
	snap := agentSnap()
	for _, name := range []string{"researcher", "planner"} {
		spec := snap.Agents[name]
		spec.Tools, spec.RequireToolUse = []string{readFeedToolName}, false
		snap.Agents[name] = spec
	}
	gen := &feedHandoffGenerator{session: sid}
	a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
	gen.st, gen.state = a.st, a.st.SessionStateOf().Writer(nil)
	a.SetSessionState(func(string) domain.SessionState { return gen.state }, nil, nil)
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
	gen.mu.Lock()
	rootCalls, sourceCalls, sinkCalls, rootSawSentinel := gen.rootCalls, gen.sourceCalls, gen.sinkCalls, gen.rootSawSentinel
	gen.mu.Unlock()
	if rootCalls != 3 || sourceCalls != 2 || sinkCalls != 0 || !rootSawSentinel {
		t.Fatalf("calls root=%d source=%d sink=%d rootSawSentinel=%v", rootCalls, sourceCalls, sinkCalls, rootSawSentinel)
	}
	found := false
	for _, ev := range events {
		found = found || strings.Contains(ev.Text, "cannot be shared with the current delegated agent")
	}
	if !found {
		t.Fatalf("missing sibling visibility denial: %+v", events)
	}
}

func TestChildFeedAuditRestoresAcrossRestartAndRechecksSourceAgent(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			const sid = "restart-child-feed"
			snap := agentSnap()
			for _, name := range []string{"researcher", "planner"} {
				spec := snap.Agents[name]
				spec.Tools, spec.RequireToolUse = []string{readFeedToolName}, false
				snap.Agents[name] = spec
			}
			gen := &feedHandoffGenerator{session: sid}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			gen.st, gen.state = a.st, a.st.SessionStateOf().Writer(nil)
			a.SetSessionState(func(string) domain.SessionState { return gen.state }, nil, nil)
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			path := a.st.Path()
			if err := a.st.Close(); err != nil {
				t.Fatal(err)
			}
			db, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			probe := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"*": {{content: "continued"}}}}}
			fresh := New(fakeProviderStore{}, db, eventbus.New(), standInProvider{}, func() registry.Snapshot { return snap })
			installTestRestrictedAdmission(fresh)
			installTestSourceAdmissions(fresh, func() registry.Snapshot { return snap })
			fresh.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return probe, nil }
			if err := fresh.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, fresh, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if probe.callCount() != 1 || !completed(events) {
				t.Fatalf("authorized restart did not continue: calls=%d events=%+v", probe.callCount(), events)
			}
			seen := false
			for _, msg := range probe.calls[0] {
				seen = seen || strings.Contains(msg.Content, "private handoff sentinel")
			}
			if !seen {
				t.Fatal("approved handoff missing after restart")
			}
			spec := snap.Agents["researcher"]
			spec.Tools = []string{}
			snap.Agents["researcher"] = spec
			events = drainEvents(t, mustRun(t, fresh, domain.GoalRequest{SessionID: sid, Goal: "continue again", Model: "prov/m1"}))
			if probe.callCount() != 1 {
				t.Fatalf("provider called after source permission revoked: %d", probe.callCount())
			}
			found := false
			for _, ev := range events {
				found = found || strings.Contains(ev.Text, "current agent tool policy")
			}
			if !found {
				t.Fatalf("missing source-policy denial: %+v", events)
			}
		})
	}
}
