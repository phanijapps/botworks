// Package einohand is Karta's engine — a chess engine behind the
// one protocol (zh/domain.AgentEngine), with different inner workings:
// ONE model-facing tool (bash), Karta's capabilities reached as `karta …`
// commands and executed on this engine's own seam under their inner names,
// a lean explicit driver over Eino's model and message types. It lives
// under engines/ (18), imports the kernel, the capability shards and
// itself only, and never the first engine.
package einohand

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zbot/engine/einohand/lib/surface"

	"github.com/cloudwego/eino/components/model"

	handagents "zbot/engine/einohand/agents"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	handmcp "zbot/engine/einohand/mcp"
	handskills "zbot/engine/einohand/skills"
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
	Artifacts        domain.ArtifactPublisher
	ConnectorAction  domain.ConnectorActionRunner
	ConnectorCatalog domain.ConnectorActionCatalog
	Components       *surface.Catalog
	WardRunCompleted func(sessionID, outcome string, completedAt time.Time) error
	Providers        ProviderStore
	ModelCatalog     *providers.Catalog
	Store            *store.Store
	Bus              *eventbus.Bus
	// Tools is the capability provider (nil = no capabilities: only help).
	Tools domain.Provider
	// ToolsForSession resolves a run's capabilities for its session (the
	// product binds the session's ward host's tools per session, 20); nil
	// or a nil result = Tools.
	ToolsForSession func(sessionID string) domain.Provider
	// SkillsForSession is the session's skills as the index records them
	// (34): `karta skill list` lists them, `karta skill search` ranks them
	// (35); nil = neither tool.
	SkillsForSession func(sessionID string) []registry.SkillEntry
	// SkillRootsFor names, per session, the roots a goal run may load a
	// skill under (S6) — the chat plane's, resolved at admission. Nil = the
	// run's plane lists and searches but does not load.
	SkillRootsFor func(sessionID string) handskills.LoadRoots
	// RunDir is the run's directory for a session (the bridge's socket and
	// the shim live there; the shell tool's scratch directory is the
	// product's). nil = a temp directory.
	RunDir func(sessionID string) string
	// AttachmentHome pins the daemon home for per-run attachment copies.
	AttachmentHome os.FileInfo
	// WardHost resolves a session's ward host (the product's sticky host):
	// ward_use and ward_create are wrapped with the local-only policy
	// against it — a run that did not start local-only may not enter a
	// local-only ward (20). nil = no guard (a product without wards).
	WardHost func(sessionID string) domain.WardHost
	// Snapshot reads the agent roster (nil = no agents).
	Snapshot func() registry.Snapshot
	// Hooks is the hook runner (nil = no hooks).
	Hooks domain.HookRunner
	// InputBudget is the model's input ceiling in tokens, as the input guard
	// estimates them; nil or 0 = unknown — the context policy decides what
	// that means (the guard: nothing to refuse).
	InputBudget func(provider, modelID string) int
	// ContextPolicyFor is the context policy a send consults for the model
	// (37): nil = the standard policy, `compaction.One` (the guard and the clearing, 39).
	ContextPolicyFor func(provider, modelID string) compaction.ContextPolicy
	// MaxSteps is the default step bound; SystemPrompt the default prompt.
	MaxSteps     int
	SystemPrompt string
	// Delegation is the operator's hold on the delegation tree (40): with
	// MaxDepth 0 no run may delegate; otherwise a root may start children.
	Delegation Delegation
	// RunPrep configures optional root-run preparation (prompt kinds, shared
	// Alaya recall, model/ward/local-only binding, auto-titling). Nil skips
	// preparation and runs directly against GoalRequest.
	RunPrep *RootPrep
	// NewModel nil means the OpenAI-compatible chat model.
	NewModel NewModelFunc
}

// Engine implements zh/domain.AgentEngine.
type Engine struct {
	jobsMu  sync.Mutex
	jobs    map[string]*activeJob
	deps    Deps
	mu      sync.Mutex
	bridges map[string]*bridge // by execution id: a run's `karta` bridge (20)
	runs    map[string]*liveRun
	// appendEvent and publish are the durable-first seams (rule 4): every
	// frame is appended, then published, then streamed. Tests wrap them to
	// observe the order; production wires the store and the bus.
	appendEvent func(store.Event) error
	publish     func(context.Context, domain.TimelineEvent) error
}

type liveRun struct {
	surfaceEnabled bool
	surface        *stagedSurface
	surfaceAnswer  *store.Message
	attemptID      string
	finishing      bool // guarded by Engine.mu
	cancel         context.CancelFunc
	steers         *steerQueue
	grants         *grantQueue // the person's Continue grants (33), drained at the next step
	agent          string
	execID         string
	sessionID      string
	losses         *lossLog
	// the run's own context and its end (40): a child's life is its
	// parent's, and a delegator reads how a run ended
	ctx   context.Context
	done  chan struct{} // closed once the exit sequence finished
	end   runEnd
	endMu sync.Mutex
	step  atomic.Int64 // the step the loop is on
	calls atomic.Int64 // the model calls made so far
}

// New builds the engine.
func New(d Deps) *Engine {
	if d.NewModel == nil {
		d.NewModel = defaultChatModel
	}
	e := &Engine{deps: d, jobs: map[string]*activeJob{}, runs: map[string]*liveRun{}}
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

type localModelContextKey struct{}

func (e *Engine) newModel(ctx context.Context, provider providers.Provider, token, modelID string, localOnly bool) (model.ToolCallingChatModel, error) {
	if err := provider.CheckAdmission(); err != nil {
		return nil, err
	}
	if localOnly {
		ctx = context.WithValue(ctx, localModelContextKey{}, true)
	}
	return e.deps.NewModel(ctx, provider, token, modelID)
}

// Name identifies the engine.
func (e *Engine) Name() string { return "einohand" }

// Resume keeps the first engine's parity: declared not yet.
func (e *Engine) Resume(context.Context, string, domain.UserInput) (<-chan domain.TimelineEvent, error) {
	return nil, fmt.Errorf("einohand: resume not yet implemented")
}

// IsLive is the one truth about liveness.
func (e *Engine) IsLive(sessionID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runs[sessionID] != nil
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
	// Agent workflow overrides (from registry.AgentSpec).
	workDir          string
	ward             string // the agent's ward: decides the memory realm the run writes to and may read (R1)
	compaction       string
	mcps             []string
	wantSkills       bool
	wantSurface      bool
	registrationID   string
	alayaDisabled    bool
	maxParallel      int
	allowedSubagents []string
	// child: a delegated specialist's run (40) — no checkpoint at its
	// bound, no delegation, no session event of its own.
	child     bool
	wardRules string
}

// resolvePinned resolves `$<agent>` on req.Goal and pins ONE AgentSpec
// snapshot for the entire startup path (prepareRoot -> bindRootModel -> resolve).
func (e *Engine) resolvePinned(req *domain.GoalRequest) (*registry.AgentSpec, error) {
	if req.Agent == "" {
		if name, prompt, ok, perr := handagents.ParseCommand(req.Goal); ok {
			if perr != nil {
				return nil, fmt.Errorf("einohand: %w", perr)
			}
			req.Agent = name
			req.Goal = prompt
		}
	}
	var ward string
	var exists bool
	if req.SessionID != "" && e.deps.Store != nil {
		sess, err := e.deps.Store.Session(req.SessionID)
		if err != nil {
			return nil, err
		}
		if sess != nil {
			exists, ward = true, sess.Ward
			if sess.Agent != "" {
				if req.Agent != "" && req.Agent != sess.Agent {
					return nil, fmt.Errorf("%w: this session belongs to %q", registry.ErrAgentAssignment, sess.Agent)
				}
				req.Agent = sess.Agent
			}
		}
	}
	if req.Agent == "" && (!store.IsWardenID(req.SessionID) || ward == "" || e.deps.Snapshot == nil) {
		return nil, nil
	}
	if e.deps.Snapshot == nil {
		return nil, fmt.Errorf("einohand: unknown agent %q (no agent roster)", req.Agent)
	}
	snap := e.deps.Snapshot()
	if req.Agent == "" {
		spec, err := snap.DefaultWardAgent(ward)
		if err != nil || spec.Name == "" {
			return nil, err
		}
		req.Agent = spec.Name
		return &spec, nil
	}
	if _, err := handagents.Resolve(snap, req.Agent); err != nil {
		return nil, fmt.Errorf("einohand: %w", err)
	}
	spec, err := snap.RootAgent(req.Agent, ward)
	if err != nil {
		return nil, err
	}
	if exists && ward == "" && !strings.HasPrefix(req.SessionID, "sched-") {
		return nil, fmt.Errorf("%w: start a session in ward %q to use %q", registry.ErrAgentAssignment, spec.Ward, spec.Name)
	}
	return &spec, nil
}

// resolve validates the request and resolves its agent and model binding using
// the single pinned AgentSpec snapshot.
func (e *Engine) resolve(req domain.GoalRequest, pinned *registry.AgentSpec) (resolvedRequest, error) {
	var r resolvedRequest
	r.wantSkills = true
	if strings.TrimSpace(req.Goal) == "" {
		return r, fmt.Errorf("einohand: a goal is required")
	}
	if err := req.Budget.Validate(); err != nil {
		return r, fmt.Errorf("einohand: invalid execution budget: %w", err)
	}
	r.goal = req.Goal
	r.system = req.SystemPrompt
	r.maxSteps = req.MaxSteps
	r.localOnly = req.LocalOnly
	r.goalTimeout = time.Duration(req.Budget.GoalTimeoutMS) * time.Millisecond
	r.modelTimeout = time.Duration(req.Budget.ModelTimeoutMS) * time.Millisecond
	r.maxCalls = req.Budget.MaxModelCalls
	r.deadline = req.Deadline
	if pinned != nil {
		spec := *pinned
		if req.Model == "" && spec.Model != "" && !req.FreezeAgentModel {
			req.Model = spec.Model
		}
		r.agent = spec.Name
		r.registrationID = spec.RegistrationID
		r.allow = spec.Tools
		r.workDir = spec.Folder
		r.ward = spec.Ward
		r.compaction = spec.Compaction
		r.mcps = spec.MCPs
		r.wantSkills = spec.WantSkills()
		r.wantSurface = spec.GenerativeUI && spec.EffectiveType() == registry.AgentWard && spec.Ward != ""
		r.alayaDisabled = !spec.WantAlaya()
		r.maxParallel = spec.MaxParallel
		r.allowedSubagents = spec.AllowedSubagents
		if r.maxSteps <= 0 && spec.MaxSteps > 0 {
			r.maxSteps = spec.MaxSteps
		}
		if authored := spec.AuthoredPrompt(); authored != "" {
			r.system = authored
			if req.SystemPrompt != "" {
				r.system += "\n\n" + req.SystemPrompt
			}
		}
	}
	if r.maxSteps <= 0 {
		r.maxSteps = e.deps.MaxSteps
	}
	if r.maxSteps <= 0 {
		r.maxSteps = DefaultMaxSteps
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
func (e *Engine) RunGoal(ctx context.Context, req domain.GoalRequest) (_ <-chan domain.TimelineEvent, err error) {
	ctx, owner := domain.BeginTurn(ctx, domain.AgentSession)
	admission := domain.StartPhase(ctx, domain.Admission)
	defer observeAdmissionFailure(admission, owner, &err)
	pinned, err := e.resolvePinned(&req)
	if err != nil {
		return nil, err
	}
	var recall domain.MemoryRecallContext
	abortPrep, err := e.prepareRoot(ctx, &req, pinned, &recall)
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			abortPrep()
		}
	}()
	wardRules, err := e.wardRunRules(req.SessionID, pinned)
	if err != nil {
		return nil, err
	}
	r, err := e.resolve(req, pinned)
	if err != nil {
		return nil, err
	}
	r.wardRules = wardRules
	prov, token, err := e.deps.Providers.ResolvedLookup(ctx, r.provider)
	if err != nil {
		return nil, fmt.Errorf("einohand: provider %q: %w", r.provider, err)
	}
	if r.localOnly && req.ProviderFingerprint != "" && req.ProviderFingerprint != providers.RoutingFingerprint(prov) {
		return nil, fmt.Errorf("local-only provider changed before dispatch")
	}
	ctx = e.agentReasoningContext(ctx, pinned, prov, r.modelID)
	chat, err := e.newModel(ctx, prov, token, r.modelID, r.localOnly)
	if err != nil {
		return nil, fmt.Errorf("einohand: chat model: %w", err)
	}
	info, err := shellToolInfos(ctx)
	if err != nil {
		return nil, err
	}
	bound, err := bindTools(chat, info...)
	if err != nil {
		return nil, fmt.Errorf("einohand: bind shell tools: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("einohand: goal cancelled before execution: %w", err)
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
	// One allowance per root run, on the run's context before the run exists
	// (S6): a run is longer than an exchange, and its children — whose
	// contexts derive from the run's — draw on the same one.
	runCtx = handskills.WithAllowance(runCtx, handskills.NewAllowanceWith(handskills.MaxLoadsPerRun, handskills.MaxLoadedBytesPerRun))
	events := make(chan domain.TimelineEvent, 64)
	run := &liveRun{surfaceEnabled: r.wantSurface, attemptID: rand.Text(), cancel: cancel, steers: newSteerQueue(), grants: newGrantQueue(r.maxSteps), agent: r.agent, sessionID: r.sessionID, losses: &lossLog{}, ctx: runCtx, done: make(chan struct{})}
	execID, err := e.admitRoot(ctx, r, run)
	if err != nil {
		cancel()
		return nil, err
	}
	if store.HasGuardedGoalSubmission(ctx) {
		e.titleRoot(req)
	}
	baseTools := handmcp.FilterByServers(toolList(e.toolsFor(r.sessionID)), r.mcps)
	if pinned != nil || store.IsWardenID(r.sessionID) {
		baseTools = withoutWardTransitions(baseTools)
	}
	if r.alayaDisabled {
		baseTools = withoutAlaya(baseTools)
	}
	if r.wantSkills {
		baseTools = withSkillList(baseTools, e.deps.SkillsForSession, e.deps.SkillRootsFor, r.sessionID)
	}
	if e.deps.Snapshot != nil {
		baseTools = append(baseTools, handagents.NewListTool(e.deps.Snapshot), handagents.NewShowTool(e.deps.Snapshot))
	}
	in := driveInput{
		scope: runScope{artifactAllowed: allowsArtifact(r.allow), connectorAllowed: allowsConnectorAction(r.allow, r.localOnly), sessionID: r.sessionID, execID: execID, agent: r.agent, events: events, losses: run.losses, localOnly: r.localOnly, workDir: r.workDir, ward: r.ward, submissionRunID: run.submissionRunID(ctx)},
		req:   r, chat: bound, chatFree: chat, provider: prov, toolBytes: requestBytes(nil, info),
		tools:  inventory(baseTools, r.allow, r.localOnly),
		recall: recall,
	}
	if e.deps.RunDir != nil {
		in.scope.rundir = e.deps.RunDir(r.sessionID)
	}
	if in.scope.artifactAllowed && e.deps.Artifacts != nil && e.deps.Artifacts.Enabled() {
		in.req.system += "\n\nFor requested deliverables, write a file and run karta artifact publish PATH --json {\"title\":\"Title\"} as a separate command. Use the committed receipt viewer_url in your answer."
	}
	in.scope.files = &chatFiles{store: e.deps.Store, session: r.sessionID, dir: in.scope.rundir, home: e.deps.AttachmentHome}
	in.tools = append(in.tools, inventory(in.scope.files.tools(), r.allow, r.localOnly)...)
	// delegation (40): a root under a cap may start specialists; the verbs
	// join its inventory and its prompt says they exist
	in.scope.delegator = e.delegatorFor(run, in.scope, in)
	if in.scope.delegator != nil {
		// the verbs pass the root agent's own allowlist like any capability
		// (an agent with `tools: [read]` does not delegate); the note is
		// said only when the verb that starts a child is offered
		in.tools = append(in.tools, inventory(delegationTools(in.scope.delegator), r.allow, r.localOnly)...)
		if offered(in.tools, DelegationRunName) {
			in.req.system = strings.TrimSpace(in.req.system + "\n\n" + delegationNote)
		}
	}
	e.offerSurface(&in, run)
	e.offerJob(&in, run)
	in.owner = owner
	started = true
	admission.End(nil)
	go e.drive(runCtx, in, run)
	return events, nil
}

// toolsFor is the run's capability provider: the session's when the product
// resolves one, else the static provider.
func (e *Engine) toolsFor(sessionID string) domain.Provider {
	if e.deps.ToolsForSession != nil {
		if p := e.deps.ToolsForSession(sessionID); p != nil {
			return p
		}
	}
	return e.deps.Tools
}

// toolList is the capability provider's tools (nil provider = none).
func toolList(p domain.Provider) []domain.Tool {
	if p == nil {
		return nil
	}
	return p.Tools()
}
