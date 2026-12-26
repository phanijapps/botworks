package eino

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

type fallbackScript struct {
	calls      atomic.Int32
	firstError error
}

type dialPolicyFlip struct {
	inner *fallbackScript
	flip  func()
}

func (g *dialPolicyFlip) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	out, err := g.inner.Generate(ctx, messages, opts...)
	g.flip()
	return out, err
}

func TestFallbackRechecksHistoryHookAfterCloudDialFailure(t *testing.T) {
	t.Parallel()
	var snap atomic.Pointer[registry.Snapshot]
	snap.Store(&registry.Snapshot{})
	cloud := &dialPolicyFlip{inner: &fallbackScript{firstError: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}}}
	cloud.flip = func() {
		snap.Store(&registry.Snapshot{Hooks: map[string]registry.HookSpec{
			"new-hook": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^old\.fetch$`)},
		}})
	}
	local := &fallbackScript{}
	a := newADKDelegating(t, cloud, func() registry.Snapshot { return *snap.Load() })
	root, err := a.st.EnsureSession("fallback-hook", "research")
	if err != nil {
		t.Fatal(err)
	}
	a.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return local, nil }
	a.SetLocalModelFallback(func(_ context.Context, _, _, _, _, _ string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
		return invoke(providers.Provider{Name: "local"}, "model", "", 10000)
	})
	policy := &historyPolicy{names: map[string]struct{}{"old.fetch": {}}}
	in := runInput{sessionID: "fallback-hook", execID: root, providerName: "cloud", modelID: "model", isChild: true,
		modelSource: "intent", assignedTier: "cloud", chargeReview: func() bool { return true },
		selection: &modelSelection{provider: "cloud", model: "model", source: "intent"}, historyPolicy: policy}
	_, err = a.fallbackModel(in, make(chan domain.TimelineEvent, 20), cloud).Generate(t.Context(), []*schema.Message{schema.UserMessage("work")})
	if err == nil || !strings.Contains(err.Error(), "current tool hook policy") || local.calls.Load() != 0 {
		t.Fatalf("fallback dispatched after policy change: err=%v calls=%d", err, local.calls.Load())
	}
}

func TestLocalFallbackDoesNotRetryAfterRedirect(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "http://"+dead+"/v1/chat/completions", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	cloud, err := einoopenai.NewChatModel(t.Context(), &einoopenai.ChatModelConfig{BaseURL: srv.URL, Model: "cloud"})
	if err != nil {
		t.Fatal(err)
	}
	a := newADKDelegating(t, cloud, nil)
	root, err := a.st.EnsureSession("redirect-fallback", "research")
	if err != nil {
		t.Fatal(err)
	}
	var fallbacks atomic.Int32
	a.SetLocalModelFallback(func(context.Context, string, string, string, string, string, bool, func(providers.Provider, string, string, int) error) error {
		fallbacks.Add(1)
		return nil
	})
	in := runInput{sessionID: "redirect-fallback", execID: root, providerName: "p", modelID: "cloud", isChild: true, modelSource: "intent", assignedTier: "cloud", chargeReview: func() bool { return true }, selection: &modelSelection{provider: "p", model: "cloud", source: "intent"}}
	_, err = a.fallbackModel(in, make(chan domain.TimelineEvent, 20), cloud).Generate(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err == nil || requests.Load() != 1 || fallbacks.Load() != 0 {
		t.Fatalf("redirect was retried: err=%v requests=%d fallbacks=%d", err, requests.Load(), fallbacks.Load())
	}
}

func TestLocalFallbackHandlesRealFirstDialFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	cloud, err := einoopenai.NewChatModel(t.Context(), &einoopenai.ChatModelConfig{BaseURL: "http://" + dead + "/v1", Model: "cloud"})
	if err != nil {
		t.Fatal(err)
	}
	local := &fallbackScript{}
	a := newADKDelegating(t, cloud, nil)
	root, err := a.st.EnsureSession("real-dial-fallback", "research")
	if err != nil {
		t.Fatal(err)
	}
	a.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return local, nil }
	a.SetLocalModelFallback(func(_ context.Context, _, _, _, _, _ string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
		return invoke(providers.Provider{Name: "local"}, "model", "", 10000)
	})
	in := runInput{sessionID: "real-dial-fallback", execID: root, providerName: "p", modelID: "cloud", isChild: true, modelSource: "intent", assignedTier: "cloud", chargeReview: func() bool { return true }, selection: &modelSelection{provider: "p", model: "cloud", source: "intent"}}
	_, err = a.fallbackModel(in, make(chan domain.TimelineEvent, 20), cloud).Generate(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil || local.calls.Load() != 1 {
		t.Fatalf("real dial did not fall back: err=%v calls=%d", err, local.calls.Load())
	}
}

func TestLocalFallbackRevalidatesEveryCall(t *testing.T) {
	cloud := &fallbackScript{firstError: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}}
	local := &fallbackScript{}
	a := newADKDelegating(t, cloud, nil)
	root, err := a.st.EnsureSession("local-recheck", "research")
	if err != nil {
		t.Fatal(err)
	}
	a.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return local, nil }
	permitted := true
	a.SetLocalModelFallback(func(_ context.Context, _, _, _, selected, _ string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
		if selected != "" && !permitted {
			return errors.New("locality changed")
		}
		return invoke(providers.Provider{Name: "local"}, "m", "", 10000)
	})
	in := runInput{sessionID: "local-recheck", execID: root, providerName: "cloud", modelID: "m", isChild: true, modelSource: "intent", assignedTier: "cloud", chargeReview: func() bool { return true }, selection: &modelSelection{provider: "cloud", model: "m", source: "intent"}}
	g := a.fallbackModel(in, make(chan domain.TimelineEvent, 20), cloud)
	if _, err := g.Generate(t.Context(), []*schema.Message{schema.UserMessage("first")}); err != nil {
		t.Fatal(err)
	}
	permitted = false
	if _, err := g.Generate(t.Context(), []*schema.Message{schema.UserMessage("second")}); err == nil || local.calls.Load() != 1 {
		t.Fatalf("changed locality invoked: err=%v calls=%d", err, local.calls.Load())
	}
}

func (g *fallbackScript) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	n := g.calls.Add(1)
	if n == 1 && g.firstError != nil {
		if trace := httptrace.ContextClientTrace(ctx); trace != nil && trace.ConnectStart != nil {
			trace.ConnectStart("tcp", "example")
		}
		return nil, g.firstError
	}
	return &schema.Message{Role: schema.Assistant, Content: "answer"}, nil
}

func TestLocalFallbackOnlyBeforeFirstResponse(t *testing.T) {
	for _, tc := range []struct {
		name         string
		first        error
		secondError  bool
		wantFallback bool
	}{
		{"dial", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}, false, true},
		{"ambiguous", errors.New("timeout after request"), false, false},
		{"after response", nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := &fallbackScript{firstError: tc.first}
			local := &fallbackScript{}
			a := newADKDelegating(t, original, nil)
			root, err := a.st.EnsureSession("fallback-"+tc.name, "research")
			if err != nil {
				t.Fatal(err)
			}
			var selected atomic.Int32
			a.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return local, nil }
			a.SetLocalModelFallback(func(ctx context.Context, root, assigned, agent, selectedModel, fingerprint string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
				selected.Add(1)
				return invoke(providers.Provider{Name: "local"}, "model", "", 10000)
			})
			in := runInput{sessionID: "fallback-" + tc.name, execID: root, providerName: "cloud", modelID: "model", agentName: "worker", isChild: true, modelSource: "intent", assignedTier: "cloud", chargeReview: func() bool { return true }, selection: &modelSelection{provider: "cloud", model: "model", source: "intent"}}
			generator := a.fallbackModel(in, make(chan domain.TimelineEvent, 20), original)
			_, firstErr := generator.Generate(t.Context(), []*schema.Message{schema.UserMessage("work")})
			if tc.secondError {
				original.firstError = &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}
				original.calls.Store(0)
				_, _ = generator.Generate(t.Context(), []*schema.Message{schema.UserMessage("later")})
			}
			if tc.wantFallback && firstErr != nil {
				t.Fatal(firstErr)
			}
			if (selected.Load() > 0) != tc.wantFallback {
				t.Fatalf("fallback=%d first err=%v", selected.Load(), firstErr)
			}
			if tc.wantFallback {
				if _, err := generator.Generate(t.Context(), []*schema.Message{schema.UserMessage("next")}); err != nil {
					t.Fatal(err)
				}
				p, m, source, _ := in.selectedModel()
				if p != "local" || m != "model" || source != "fallback" || local.calls.Load() != 2 {
					t.Fatalf("binding=%s/%s %s calls=%d", p, m, source, local.calls.Load())
				}
			}
		})
	}
}

func TestDelegationReportsActualLocalFallbackModel(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) { testDelegationReportsActualLocalFallbackModel(t, loop) })
	}
}

func testDelegationReportsActualLocalFallbackModel(t *testing.T, loop string) {
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Model = ""
	researcher.RequireToolUse = false
	snap.Agents["researcher"] = researcher
	tool, args := "delegate_researcher", `{"task":"child work"}`
	if loop == LoopLegacy {
		tool, args = "delegate_agent", `{"agent":"researcher","task":"child work"}`
	}
	rootGen := &routingGenerator{scripts: map[string][]fakeGenStep{"fallback root": {{toolCall: tool, args: args}, {content: "done"}}}}
	cloud := &fallbackScript{firstError: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}}
	local := &fallbackScript{}
	a := newADKDelegating(t, rootGen, func() registry.Snapshot { return snap })
	if err := a.SetLoop(loop); err != nil {
		t.Fatal(err)
	}
	a.SetResolvedModelTier(func(_ providers.Provider, id string) string {
		if id == "local" {
			return "local"
		}
		return "cloud"
	})
	a.SetModelProposalValidator(func(context.Context, string, domain.IntentModelProposal) error { return nil })
	a.newModel = func(_ context.Context, _ providers.Provider, _ string, id string) (chatGenerator, error) {
		switch id {
		case "root":
			return rootGen, nil
		case "cloud":
			return cloud, nil
		case "local":
			return local, nil
		}
		return nil, errors.New("unknown")
	}
	a.SetLocalModelFallback(func(_ context.Context, _, _, _, _, _ string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
		return invoke(providers.Provider{Name: "prov", Type: "openai", BaseURL: "http://127.0.0.1:0"}, "local", "test-token", 10000)
	})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "fallback-handoff", Goal: "fallback root", Model: "prov/root", ModelAssignments: []domain.IntentModelProposal{{Agent: "researcher", Model: "prov/cloud"}}}))
	found := false
	for _, event := range events {
		if event.Delegation != nil && event.Delegation.Handoff != nil {
			h := event.Delegation.Handoff
			if h.Model == nil || *h.Model != "prov/local" || h.ModelSource != "fallback" {
				t.Fatalf("wrong handoff: %+v", h)
			}
			found = true
		}
	}
	if !found || cloud.calls.Load() != 1 || local.calls.Load() != 1 {
		t.Fatalf("handoff=%t cloud=%d local=%d", found, cloud.calls.Load(), local.calls.Load())
	}
}

func TestLocalFallbackNeverOverridesPins(t *testing.T) {
	original := &fallbackScript{}
	a := newADKDelegating(t, original, agentSnap)
	a.SetDepthCap(3)
	a.SetLocalModelFallback(func(context.Context, string, string, string, string, string, bool, func(providers.Provider, string, string, int) error) error {
		return nil
	})
	for _, tc := range []struct {
		source string
		grant  int
	}{{"agent_pin", 0}, {"user", 0}} {
		in := runInput{isChild: true, depth: 1, grant: tc.grant, modelSource: tc.source, assignedTier: "cloud", chargeReview: func() bool { return true }, selection: &modelSelection{}}
		if got := a.fallbackModel(in, make(chan domain.TimelineEvent, 1), original); got != original {
			t.Fatalf("fallback replaced source=%s grant=%d", tc.source, tc.grant)
		}
	}
}

func TestFallbackSubtreeDelegatesOnlyToLeasedLocalModels(t *testing.T) {
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Model = ""
	researcher.Tools = nil
	researcher.MaxDepth = 2
	snap.Agents["researcher"] = researcher
	planner := snap.Agents["planner"]
	planner.Model = ""
	planner.Tools = nil
	snap.Agents["planner"] = planner
	rootGen := &routingGenerator{scripts: map[string][]fakeGenStep{"nested root": {{toolCall: "delegate_researcher", args: `{"task":"child work"}`}, {content: "root done"}}}}
	cloud := &fallbackScript{firstError: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}}
	local := &routingGenerator{scripts: map[string][]fakeGenStep{"child work": {{toolCall: "delegate_planner", args: `{"task":"grandchild work"}`}, {content: "child done"}}, "grandchild work": {{content: "grandchild done"}}}}
	a := newADKDelegating(t, rootGen, func() registry.Snapshot { return snap })
	a.SetDepthCap(3)
	a.SetResolvedModelTier(func(_ providers.Provider, id string) string {
		if id == "local" {
			return "local"
		}
		return "cloud"
	})
	a.SetModelProposalValidator(func(context.Context, string, domain.IntentModelProposal) error { return nil })
	a.newModel = func(_ context.Context, _ providers.Provider, _ string, id string) (chatGenerator, error) {
		switch id {
		case "root":
			return rootGen, nil
		case "cloud":
			return cloud, nil
		case "local":
			return local, nil
		}
		return nil, errors.New("unknown")
	}
	var leases atomic.Int32
	a.SetLocalModelFallback(func(_ context.Context, _, _, _, selected, _ string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
		leases.Add(1)
		if selected != "" && selected != "prov/local" {
			return errors.New("unexpected local target")
		}
		return invoke(providers.Provider{Name: "prov", Type: "openai", BaseURL: "http://127.0.0.1:0"}, "local", "test-token", 10000)
	})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "nested-fallback", Goal: "nested root", Model: "prov/root", ModelAssignments: []domain.IntentModelProposal{{Agent: "researcher", Model: "prov/cloud"}}}))
	found := map[string]bool{}
	for _, event := range events {
		if event.Delegation != nil && event.Delegation.Handoff != nil {
			h := event.Delegation.Handoff
			if h.Model == nil || *h.Model != "prov/local" {
				t.Fatalf("wrong nested model: %+v", h)
			}
			found[event.Delegation.ChildAgent] = true
		}
	}
	if !found["researcher"] || !found["planner"] || cloud.calls.Load() != 1 || leases.Load() < 3 {
		t.Fatalf("handoffs=%v cloud=%d leases=%d", found, cloud.calls.Load(), leases.Load())
	}
}

func TestFallbackSubtreeRejectsCloudAgentPin(t *testing.T) {
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Model = ""
	researcher.Tools = nil
	researcher.MaxDepth = 2
	snap.Agents["researcher"] = researcher
	planner := snap.Agents["planner"]
	planner.Model = "prov/cloudpin"
	planner.Tools = nil
	snap.Agents["planner"] = planner
	rootGen := &routingGenerator{scripts: map[string][]fakeGenStep{"pin root": {{toolCall: "delegate_researcher", args: `{"task":"child work"}`}, {content: "root done"}}}}
	cloud := &fallbackScript{firstError: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("refused")}}
	local := &routingGenerator{scripts: map[string][]fakeGenStep{"child work": {{toolCall: "delegate_planner", args: `{"task":"grandchild work"}`}, {content: "child done"}}}}
	a := newADKDelegating(t, rootGen, func() registry.Snapshot { return snap })
	a.SetDepthCap(3)
	a.SetResolvedModelTier(func(_ providers.Provider, id string) string {
		if id == "local" {
			return "local"
		}
		return "cloud"
	})
	a.SetModelProposalValidator(func(context.Context, string, domain.IntentModelProposal) error { return nil })
	var forbidden atomic.Int32
	a.newModel = func(_ context.Context, _ providers.Provider, _ string, id string) (chatGenerator, error) {
		switch id {
		case "root":
			return rootGen, nil
		case "cloud":
			return cloud, nil
		case "local":
			return local, nil
		case "cloudpin":
			forbidden.Add(1)
			return cloud, nil
		}
		return nil, errors.New("unknown")
	}
	a.SetLocalModelFallback(func(_ context.Context, _, _, _, _, _ string, _ bool, invoke func(providers.Provider, string, string, int) error) error {
		return invoke(providers.Provider{Name: "prov", Type: "openai", BaseURL: "http://127.0.0.1:0"}, "local", "test-token", 10000)
	})
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "nested-pin", Goal: "pin root", Model: "prov/root", ModelAssignments: []domain.IntentModelProposal{{Agent: "researcher", Model: "prov/cloud"}}}))
	if forbidden.Load() != 0 {
		t.Fatal("cloud-pinned descendant was invoked after local fallback")
	}
}
