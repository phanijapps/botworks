// Package einohand is Karta's second engine — a chess engine behind the
// one protocol (zh/domain.AgentEngine), with different inner workings:
// ONE model-facing tool (bash), Karta's capabilities reached as `karta …`
// commands and executed on this engine's own seam under their inner names,
// a lean explicit driver over Eino's model and message types. It lives
// under engines/ (18), imports the kernel, the capability shards and
// itself only, and never the first engine.
package einohand

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// DefaultMaxSteps bounds a run when neither the request nor the deps do.
const DefaultMaxSteps = 32

// ProviderStore is what the engine needs from the providers shard.
type ProviderStore interface {
	ResolvedLookup(ctx context.Context, name string) (providers.Provider, string, error)
}

// NewModelFunc builds the framework's chat model for one binding; tests
// replace it with a fake.
type NewModelFunc func(ctx context.Context, prov providers.Provider, token, modelID string) (model.ToolCallingChatModel, error)

// Deps is everything the composition root hands the engine.
type Deps struct {
	Providers ProviderStore
	Store     *store.Store
	Bus       *eventbus.Bus
	// Tools is the capability provider (nil = no capabilities: only help).
	Tools domain.Provider
	// Snapshot reads the agent roster (nil = no agents).
	Snapshot func() registry.Snapshot
	// Hooks is the hook runner (nil = no hooks).
	Hooks domain.HookRunner
	// InputBudget is the model's input ceiling in bytes; nil or 0 = no guard.
	InputBudget func(provider, modelID string) int
	// MaxSteps is the default step bound; SystemPrompt the default prompt.
	MaxSteps     int
	SystemPrompt string
	// NewModel nil means the OpenAI-compatible chat model.
	NewModel NewModelFunc
}

// Engine implements zh/domain.AgentEngine.
type Engine struct {
	deps Deps
	mu   sync.Mutex
	runs map[string]*liveRun
	// appendEvent and publish are the durable-first seams (rule 4): every
	// frame is appended, then published, then streamed. Tests wrap them to
	// observe the order; production wires the store and the bus.
	appendEvent func(store.Event) error
	publish     func(context.Context, domain.TimelineEvent) error
}

type liveRun struct {
	cancel    context.CancelFunc
	steers    *steerQueue
	agent     string
	execID    string
	sessionID string
	losses    *lossLog
}

// New builds the engine.
func New(d Deps) *Engine {
	if d.NewModel == nil {
		d.NewModel = func(ctx context.Context, prov providers.Provider, token, modelID string) (model.ToolCallingChatModel, error) {
			return einoopenai.NewChatModel(ctx, &einoopenai.ChatModelConfig{BaseURL: prov.BaseURL, APIKey: token, Model: modelID})
		}
	}
	e := &Engine{deps: d, runs: map[string]*liveRun{}}
	e.appendEvent = func(ev store.Event) error {
		if e.deps.Store == nil {
			return nil
		}
		return e.deps.Store.AppendEvent(ev)
	}
	e.publish = func(ctx context.Context, evt domain.TimelineEvent) error {
		if e.deps.Bus == nil {
			return nil
		}
		return e.deps.Bus.Publish(ctx, evt)
	}
	return e
}

// Name identifies the engine.
func (e *Engine) Name() string { return "einohand" }

// Resume keeps the first engine's parity: declared not yet.
func (e *Engine) Resume(context.Context, string, domain.UserInput) (<-chan domain.TimelineEvent, error) {
	return nil, fmt.Errorf("einohand: resume not yet implemented")
}

// Cancel stops a session's live run; idempotent on idle sessions.
func (e *Engine) Cancel(_ context.Context, sessionID string) error {
	e.mu.Lock()
	run := e.runs[sessionID]
	e.mu.Unlock()
	if run != nil {
		run.cancel()
	}
	return nil
}

// IsLive is the one truth about liveness.
func (e *Engine) IsLive(sessionID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runs[sessionID] != nil
}

func (e *Engine) register(sessionID string, run *liveRun) {
	e.mu.Lock()
	e.runs[sessionID] = run
	e.mu.Unlock()
}

// release unregisters the run — only if the slot still points at THIS run
// (a newer run on the same session must not be clobbered).
func (e *Engine) release(sessionID string, run *liveRun) {
	e.mu.Lock()
	if e.runs[sessionID] == run {
		delete(e.runs, sessionID)
	}
	e.mu.Unlock()
}

// resolvedRequest is a validated GoalRequest with its agent and model.
type resolvedRequest struct {
	sessionID, goal, system, provider, modelID, agent string
	allow                                             []string
	localOnly                                         bool
	maxSteps, maxCalls                                int
	deadline                                          time.Time
	goalTimeout, modelTimeout                         time.Duration
}

// resolve validates the request and resolves its agent and model binding.
func (e *Engine) resolve(req domain.GoalRequest) (resolvedRequest, error) {
	var r resolvedRequest
	if strings.TrimSpace(req.Goal) == "" {
		return r, fmt.Errorf("einohand: a goal is required")
	}
	if err := req.Budget.Validate(); err != nil {
		return r, fmt.Errorf("einohand: invalid execution budget: %w", err)
	}
	r.goal = req.Goal
	r.system = req.SystemPrompt
	r.maxSteps = req.MaxSteps
	if r.maxSteps <= 0 {
		r.maxSteps = e.deps.MaxSteps
	}
	if r.maxSteps <= 0 {
		r.maxSteps = DefaultMaxSteps
	}
	r.localOnly = req.LocalOnly
	r.goalTimeout = time.Duration(req.Budget.GoalTimeoutMS) * time.Millisecond
	r.modelTimeout = time.Duration(req.Budget.ModelTimeoutMS) * time.Millisecond
	r.maxCalls = req.Budget.MaxModelCalls
	r.deadline = req.Deadline
	if req.Model == "" && e.deps.Snapshot != nil && req.Agent != "" {
		if spec, ok := e.deps.Snapshot().Agents[req.Agent]; ok && spec.Model != "" && !req.FreezeAgentModel {
			req.Model = spec.Model
		}
	}
	if req.Agent != "" {
		if e.deps.Snapshot == nil {
			return r, fmt.Errorf("einohand: unknown agent %q (no agent roster)", req.Agent)
		}
		spec, ok := e.deps.Snapshot().Agents[req.Agent]
		if !ok {
			return r, fmt.Errorf("einohand: unknown agent %q", req.Agent)
		}
		r.agent = spec.Name
		r.allow = spec.Tools
		if spec.SystemPrompt != "" {
			r.system = spec.SystemPrompt
		}
		if req.SystemPrompt != "" {
			r.system = strings.TrimSpace(r.system) + "\n\n" + req.SystemPrompt
		}
	}
	if r.system == "" {
		r.system = e.deps.SystemPrompt
	}
	modelRef := req.Model
	providerName, modelID, found := strings.Cut(modelRef, "/")
	if !found || providerName == "" || modelID == "" {
		return r, fmt.Errorf("einohand: invalid model reference %q (want provider/model-id)", modelRef)
	}
	r.provider, r.modelID = providerName, modelID
	r.sessionID = req.SessionID
	if r.sessionID == "" {
		r.sessionID = fmt.Sprintf("goal-%d-%d", time.Now().UnixNano(), nextID())
	}
	return r, nil
}

// RunGoal starts a run toward req.Goal and streams its steps until the run
// completes, fails, or is cancelled; the channel closes exactly once.
func (e *Engine) RunGoal(ctx context.Context, req domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	r, err := e.resolve(req)
	if err != nil {
		return nil, err
	}
	prov, token, err := e.deps.Providers.ResolvedLookup(ctx, r.provider)
	if err != nil {
		return nil, fmt.Errorf("einohand: provider %q: %w", r.provider, err)
	}
	execID, err := e.deps.Store.EnsureSession(r.sessionID, string(domain.SessionTypeResearch))
	if err != nil {
		return nil, err
	}
	chat, err := e.deps.NewModel(ctx, prov, token, r.modelID)
	if err != nil {
		return nil, fmt.Errorf("einohand: chat model: %w", err)
	}
	info, err := (bashTool{}).Info(ctx)
	if err != nil {
		return nil, err
	}
	bound, err := bindTools(chat, info)
	if err != nil {
		return nil, fmt.Errorf("einohand: bind the bash tool: %w", err)
	}
	// The run outlives the caller's request (the first engine's F-23
	// detach: the daemon's handler returns at once); Cancel is the seam.
	// One cancel function, whichever bound applies: the request's deadline,
	// else the goal timeout, else none.
	base := context.WithoutCancel(ctx)
	var runCtx context.Context
	var cancel context.CancelFunc
	switch {
	case !r.deadline.IsZero():
		runCtx, cancel = context.WithDeadline(base, r.deadline)
	case r.goalTimeout > 0:
		runCtx, cancel = context.WithTimeout(base, r.goalTimeout)
	default:
		runCtx, cancel = context.WithCancel(base)
	}
	events := make(chan domain.TimelineEvent, 64)
	run := &liveRun{cancel: cancel, steers: newSteerQueue(), agent: r.agent, execID: execID, sessionID: r.sessionID, losses: &lossLog{}}
	e.register(r.sessionID, run)
	in := driveInput{
		scope: runScope{sessionID: r.sessionID, execID: execID, agent: r.agent, events: events, losses: run.losses},
		req:   r, chat: bound, provider: prov,
		tools: inventory(toolList(e.deps.Tools), r.allow, r.localOnly),
	}
	go e.drive(runCtx, in, run)
	return events, nil
}

// toolList is the capability provider's tools (nil provider = none).
func toolList(p domain.Provider) []domain.Tool {
	if p == nil {
		return nil
	}
	return p.Tools()
}
