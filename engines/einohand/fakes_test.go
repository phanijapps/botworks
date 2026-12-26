package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// scriptStep is one model reply: text, tool calls, an error, or a block.
type scriptStep struct {
	text  string
	calls []schema.ToolCall
	// reasoning is the thinking the step's reply carries (ReasoningContent);
	// reasoningTokens is what its usage reports as thinking tokens.
	reasoning       string
	reasoningTokens int
	err             error
	block           bool
	// stubborn: a blocking step that ignores its context — a model call
	// (or a tool) that runs past the run's end (40: the parent's join
	// gives up on it and the daemon must not panic)
	stubborn bool
	release  chan struct{} // the channel a blocking step waits on (nil: the model's own)
	// react answers from the request itself (40): a step whose call needs
	// what the previous tool returned — the child a `delegate run` started.
	react func(msgs []*schema.Message) *schema.Message
}

// fakeModel is the framework's chat model, scripted: every Generate takes
// the next step, records the request and the tool definitions it was
// offered (none, unbound), and can block until released or cancelled.
type fakeModel struct {
	mu       sync.Mutex
	script   []scriptStep
	calls    int
	release  chan struct{}
	requests [][]*schema.Message
	tools    [][]*schema.ToolInfo // per request: the definitions offered
}

func (f *fakeModel) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return f.generate(ctx, msgs, nil, opts...) // unbound: offers nothing (33)
}

func (b *boundFake) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return b.generate(ctx, msgs, b.defs, opts...)
}

// generate is the one script consumer: it records the request with the
// definitions it was offered, then answers the next step.
func (f *fakeModel) generate(ctx context.Context, msgs []*schema.Message, offered []*schema.ToolInfo, opts ...model.Option) (*schema.Message, error) {
	f.mu.Lock()
	f.requests = append(f.requests, msgs)
	f.tools = append(f.tools, offered)
	step := scriptStep{err: errors.New("fake: script exhausted")}
	if f.calls < len(f.script) {
		step = f.script[f.calls]
	}
	f.calls++
	f.mu.Unlock()
	if step.block {
		release := step.release
		if release == nil {
			release = f.release
		}
		if step.stubborn {
			<-release
			return nil, context.Canceled // the run it belonged to is gone by now
		} else {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	if step.err != nil {
		return nil, step.err
	}
	if step.react != nil {
		if m := step.react(msgs); m != nil {
			return m, nil
		}
	}
	return &schema.Message{Role: schema.Assistant, Content: step.text, ToolCalls: step.calls, ReasoningContent: step.reasoning,
		ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 5,
			CompletionTokensDetails: schema.CompletionTokensDetails{ReasoningTokens: step.reasoningTokens}}}}, nil
}

func (f *fakeModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("fake: streaming not used")
}

// WithTools binds the definitions for THIS model only: the bound model
// records them with every request, the unbound one records none (33: the
// checkpoint and the final answer go through the unbound model).
func (f *fakeModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return &boundFake{fakeModel: f, defs: tools}, nil
}

type boundFake struct {
	*fakeModel
	defs []*schema.ToolInfo
}

func (b *boundFake) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return &boundFake{fakeModel: b.fakeModel, defs: tools}, nil
}

func (f *fakeModel) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// fakeProvider offers fixed capabilities.
type fakeProvider struct{ tools []domain.Tool }

func (p fakeProvider) Tools() []domain.Tool { return p.tools }

// fakeTool records its argument and answers.
type fakeTool struct {
	name string
	out  string
	fail bool // answer with an error
	mu   sync.Mutex
	args []string
}

func (t *fakeTool) Def() domain.Def {
	return domain.Def{Name: t.name, Description: "fake " + t.name, ParamsJSON: `{"type":"object"}`}
}

func (t *fakeTool) Exec(_ context.Context, argsJSON string) domain.Result {
	t.mu.Lock()
	t.args = append(t.args, argsJSON)
	t.mu.Unlock()
	if t.fail {
		return domain.Result{Err: errors.New("inner tool broke")}
	}
	if t.out == "" {
		return domain.Result{Output: "ok:" + t.name}
	}
	return domain.Result{Output: t.out}
}

func (t *fakeTool) calls() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.args...)
}

// fakeHooks decides by tool name; anything unlisted is allowed.
type fakeHooks struct {
	mu            sync.Mutex
	decisions     map[string]domain.HookDecision
	postDecisions map[string]domain.HookDecision
	seen          []domain.HookEvent
	ctxErrs       []error                // the context's state at each event (a hook run with an expired one)
	onEvent       func(domain.HookEvent) // called for every event a runner sees
}

func (h *fakeHooks) Run(ctx context.Context, ev domain.HookEvent) (domain.HookDecision, error) {
	h.mu.Lock()
	h.seen = append(h.seen, ev)
	h.ctxErrs = append(h.ctxErrs, ctx.Err())
	onEvent := h.onEvent
	h.mu.Unlock()
	if onEvent != nil {
		onEvent(ev)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if d, ok := h.decisions[ev.ToolName]; ok && ev.Event == domain.HookPreToolUse {
		return d, nil
	}
	if d, ok := h.postDecisions[ev.ToolName]; ok && ev.Event == domain.HookPostToolUse {
		return d, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func (h *fakeHooks) events() []domain.HookEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]domain.HookEvent(nil), h.seen...)
}

// lastCtxErr is the context's state when the runner last saw the event.
func (h *fakeHooks) lastCtxErr(event domain.HookEventName) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var err error
	for i, ev := range h.seen {
		if ev.Event == event && i < len(h.ctxErrs) {
			err = h.ctxErrs[i]
		}
	}
	return err
}

// fakeProviders resolves any name to one inert provider — or to the one a
// test installed (a provider whose endpoint takes earlier reasoning back).
type fakeProviders struct{ prov *providers.Provider }

func (f fakeProviders) ResolvedLookup(context.Context, string) (providers.Provider, string, error) {
	if f.prov != nil {
		return *f.prov, "token", nil
	}
	return providers.Provider{Name: "fake", Type: "openai-compatible", BaseURL: "http://127.0.0.1:1"}, "token", nil
}

// harness is one engine under test with its fakes.
// scriptQueue hands each run its own script (the contract fixture's
// starters queue a script, then start the run).
type scriptQueue struct {
	mu    sync.Mutex
	queue [][]scriptStep
	last  []scriptStep
}

func (q *scriptQueue) set(steps ...scriptStep) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queue = [][]scriptStep{steps}
}

func (q *scriptQueue) take() []scriptStep {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) == 0 {
		return q.last
	}
	s := q.queue[0]
	q.queue = q.queue[1:]
	q.last = s
	return s
}

type harness struct {
	t         *testing.T
	providers *fakeProviders // what every name resolves to; a test may install a provider
	engine    *Engine
	model     *fakeModel
	st        *store.Store
	bus       *eventbus.Bus
	hooks     *fakeHooks
	tools     []domain.Tool
	agent     *registry.AgentSpec
	budget    func(string, string) int
	policyFor func(string, string) compaction.ContextPolicy
	perRun    *scriptQueue
	// skillRows and skillRoots give a run the skill tools (S6): list, search —
	// and load, where roots are known.
	skillRows  func(string) []registry.SkillEntry
	skillRoots func(string) handskills.LoadRoots
	runDir     func(string) string // the run directory per session (20); nil = none
	child      *fakeModel          // the scripted model a delegated child gets (40)
}

func newHarness(t *testing.T, script ...scriptStep) *harness {
	t.Helper()
	db, err := store.Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	h := &harness{t: t, model: &fakeModel{script: script, release: make(chan struct{})}, st: db, bus: bus, providers: &fakeProviders{}}
	return h
}

func (h *harness) start() *Engine {
	if h.engine != nil {
		return h.engine
	}
	d := Deps{
		Providers: h.providers, Store: h.st, Bus: busOr(h.bus), Tools: fakeProvider{tools: h.tools},
		InputBudget: h.budget, RunDir: h.runDir, ContextPolicyFor: h.policyFor,
		SkillsForSession: h.skillRows, SkillRootsFor: h.skillRoots,
		NewModel: func(context.Context, providers.Provider, string, string) (model.ToolCallingChatModel, error) {
			if h.perRun != nil {
				// the contract fixture: one fresh scripted model per run, so
				// concurrent and sequential starters never share a script
				return &fakeModel{script: h.perRun.take(), release: make(chan struct{})}, nil
			}
			return h.model, nil
		},
	}
	if h.hooks != nil { // a typed nil must never enter the interface
		d.Hooks = h.hooks
	}
	if h.agent != nil {
		d.Snapshot = func() registry.Snapshot {
			return registry.Snapshot{Agents: map[string]registry.AgentSpec{h.agent.Name: *h.agent}}
		}
	}
	h.engine = New(d)
	return h.engine
}

func busOr(b *eventbus.Bus) *eventbus.Bus {
	if b == nil {
		return nil
	}
	return b
}

func (h *harness) run(ctx context.Context, goal string) (<-chan domain.TimelineEvent, error) {
	req := domain.GoalRequest{SessionID: "s-" + h.t.Name(), Goal: goal, Model: "fake/m"}
	if h.agent != nil {
		req.Agent = h.agent.Name
	}
	return h.start().RunGoal(ctx, req)
}

// drain collects until the channel closes.
func drain(t *testing.T, ch <-chan domain.TimelineEvent) []domain.TimelineEvent {
	t.Helper()
	var out []domain.TimelineEvent
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-time.After(5 * time.Second):
			t.Fatalf("drain: channel did not close (got %d events)", len(out))
		}
	}
}

func toolArgs(command string) string {
	b, _ := json.Marshal(map[string]any{"command": command, "description": "test"})
	return string(b)
}

// toolsOf is the tool definitions every request was offered, in order.
func (f *fakeModel) toolsOf() [][]*schema.ToolInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]*schema.ToolInfo(nil), f.tools...)
}
