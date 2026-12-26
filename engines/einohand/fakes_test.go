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

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// scriptStep is one model reply: text, tool calls, an error, or a block.
type scriptStep struct {
	text    string
	calls   []schema.ToolCall
	err     error
	block   bool
	release chan struct{} // the channel a blocking step waits on (nil: the model's own)
}

// fakeModel is the framework's chat model, scripted: every Generate takes
// the next step, records the request and the tool definitions it was bound
// with, and can block until released or cancelled.
type fakeModel struct {
	mu       sync.Mutex
	script   []scriptStep
	calls    int
	release  chan struct{}
	requests [][]*schema.Message
	tools    [][]*schema.ToolInfo
}

func (f *fakeModel) Generate(ctx context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	f.mu.Lock()
	f.requests = append(f.requests, msgs)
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
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if step.err != nil {
		return nil, step.err
	}
	return &schema.Message{Role: schema.Assistant, Content: step.text, ToolCalls: step.calls,
		ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 5}}}, nil
}

func (f *fakeModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("fake: streaming not used")
}

func (f *fakeModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	f.mu.Lock()
	f.tools = append(f.tools, tools)
	f.mu.Unlock()
	return f, nil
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
	mu        sync.Mutex
	decisions map[string]domain.HookDecision
	seen      []domain.HookEvent
	onEvent   func(domain.HookEvent) // called for every event a runner sees
}

func (h *fakeHooks) Run(_ context.Context, ev domain.HookEvent) (domain.HookDecision, error) {
	h.mu.Lock()
	h.seen = append(h.seen, ev)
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
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func (h *fakeHooks) events() []domain.HookEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]domain.HookEvent(nil), h.seen...)
}

// fakeProviders resolves any name to one inert provider.
type fakeProviders struct{}

func (fakeProviders) ResolvedLookup(context.Context, string) (providers.Provider, string, error) {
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
	t      *testing.T
	engine *Engine
	model  *fakeModel
	st     *store.Store
	bus    *eventbus.Bus
	hooks  *fakeHooks
	tools  []domain.Tool
	agent  *registry.AgentSpec
	budget func(string, string) int
	perRun *scriptQueue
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
	h := &harness{t: t, model: &fakeModel{script: script, release: make(chan struct{})}, st: db, bus: bus}
	return h
}

func (h *harness) start() *Engine {
	if h.engine != nil {
		return h.engine
	}
	d := Deps{
		Providers: fakeProviders{}, Store: h.st, Bus: busOr(h.bus), Tools: fakeProvider{tools: h.tools},
		InputBudget: h.budget,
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
