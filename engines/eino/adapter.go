// Package eino implements domain.AgentEngine using CloudWeGo Eino's
// OpenAI-compatible chat model. This is the ONLY package that imports
// eino/eino-ext (constitution: engine isolation). The loop is a thin
// iteration over the spike-verified Generate + WithTools mechanics —
// not eino's agent compositions — because the bounded-loop seam needs
// direct control over step counting, cancellation checks, and
// durable-first event emission at each step.
package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zbot/shard/engine/retrieval"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
	"zbot/zh/progress"
)

// MaxSteps bounds one goal run's model calls.
const MaxSteps = 24

// ProviderStore is the providers store seam (atomic lookup+credential).
type ProviderStore interface {
	Lookup(name string) (providers.Provider, error)
	ResolvedLookup(ctx context.Context, name string) (providers.Provider, string, error)
	Secrets() providers.SecretStore
}

// chatGenerator is the slice of eino's model.ChatModel the loop needs.
// Unexported so tests can inject a fake model without a live provider.
type chatGenerator interface {
	Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error)
}

// Adapter implements domain.AgentEngine over eino's chat model.
type Adapter struct {
	provStore ProviderStore
	st        *store.Store
	bus       *eventbus.Bus
	toolProv  domain.Provider
	caps      *domain.CapabilityRegistry // the planes' capabilities (15); nil = toolProv + the MCP seam (tests)
	// snapFn supplies registry snapshots (agents for delegation); nil =
	// no agents (delegation off, agent-named runs refuse with the empty
	// list).
	snapFn           func() registry.Snapshot
	historyAdmission func(func(registry.Snapshot) error) error // short lease for historical request admission
	// stateFor supplies the session-state backend per session (nil = no
	// session-state tools offered). The adapter consumes it through the
	// domain.SessionState seam, never a driver.
	stateFor func(sessionID string) domain.SessionState
	// excerptVerifier proves post excerpts against approved views for one
	// run; nil refuses every excerpt.
	excerptVerifier func(in runInput) domain.ExcerptVerifier
	// onStateMutation fires after a session-state write commits (nil = no
	// observer). The daemon uses it to regenerate the read-only feed export.
	onStateMutation func(sessionID string)
	// depthCap bounds the delegation tree regardless of agent grants.
	depthCap               int
	parallelLimit          int
	modelProposalValidator func(context.Context, string, domain.IntentModelProposal) error
	pinnedModelPolicy      func(string, string) error
	resolvedLocalModel     func(providers.Provider, string) bool
	resolvedCloudModel     func(providers.Provider, string) bool
	resolvedModelTier      func(providers.Provider, string) string
	evidenceReviewer       EvidenceReviewer
	localModelFallback     LocalModelFallback
	restrictedAdmission    RestrictedModelAdmission
	idGen                  func() string
	// newModel builds (or fakes, in tests) the chat client on a cache miss.
	newModel func(ctx context.Context, prov providers.Provider, token, modelID string) (chatGenerator, error)

	mu           sync.Mutex
	cancels      map[string]context.CancelFunc // sessionID → cancel
	admissions   map[string]*goalAdmission
	steerTargets map[string]steerTarget
	steers       *SteerQueues // pending user messages to inject at the next model call
	// runAttr remembers the run currently executing per session (agent +
	// execution) — attribution for host-level events raised without a
	// runInput, i.e. ward transitions (run-legibility).
	runAttr map[string]runAttribution
	// wardBinder observes ward enters per session (session-row binding;
	// nil = no binding updates).
	wardBinder func(sessionID, ward string)
	// mcpTools supplies the live MCP tool plane (the retrieval plane;
	// nil = none mounted).
	mcpTools     func() []domain.Tool
	mcpAdmission func(registry.Snapshot, []domain.MCPOrigin, func() error) error
	// wards is the product's ward provider (nil = wards off: no product
	// bound the slot). Hosts are sticky per session.
	wards         domain.WardProvider
	wardHosts     map[string]domain.WardHost        // sessionID → sticky ward host
	models        map[string]chatGenerator          // cache: provider/model/key → model
	sourceIndexes map[string]*retrieval.SourceIndex // session-local approved sources
	// loop selects the run path (engine-adk-spine): LoopLegacy (the
	// hand-rolled runLoop) or LoopADK (runAgent). Both pass the
	// conformance suite during the transition; config flips it.
	loop string
	// opts are the daemon-applied context-budget knobs (slice 1).
	opts RunOptions
	// compactorFor binds the kernel compaction policy to a run's model
	// (nil = no in-run compaction). The adapter never holds the policy —
	// the backend constitution's Compaction Rule.
	compactorFor func(providerName, modelID string) domain.Compactor
	// effortOpt is the option the usage wrapper appends for an agent's
	// reasoning_effort (DefaultEffortOption; tests substitute a recorder).
	effortOpt EffortOption
	// hooks raises lifecycle events (shards/engine/hooks by default; nil = no
	// hooks). The seams live in hooks.go.
	hooks domain.HookRunner
}

// SetSessionState wires the session-state backend (the domain.SessionState
// seam) and the excerpt verifier. nil state disables the feed tools; a nil
// verifier refuses every excerpt. The daemon applies both at construction.
func (a *Adapter) SetSessionState(stateFor func(sessionID string) domain.SessionState, verify domain.ExcerptVerifier, onMutation func(sessionID string)) {
	a.stateFor = stateFor
	a.excerptVerifier = func(runInput) domain.ExcerptVerifier { return verify }
	a.onStateMutation = onMutation
}

// runChild runs a delegated child on the engine's run path: the ADK spine
// when it is the loop — children get the spine's middlewares (caps,
// skills, compaction, effort; slice 2) — the legacy loop otherwise.
func (a *Adapter) runChild(ctx context.Context, events chan domain.TimelineEvent, in runInput) (string, error) {
	if a.loop == LoopADK {
		return a.runAgent(ctx, events, in)
	}
	return a.runLoop(ctx, events, in)
}

// Engine run paths (`engine_loop`): the hand-rolled loop and the ADK spine.
const (
	LoopLegacy = "legacy"
	LoopADK    = "adk"
)

// SetLoop selects the run path (config `engine_loop`). Unknown values are
// a typed error; the daemon applies it at construction.
func (a *Adapter) SetLoop(loop string) error {
	switch loop {
	case LoopLegacy, LoopADK:
		a.loop = loop
		return nil
	}
	return fmt.Errorf("engine: unknown engine_loop %q (want %q or %q)", loop, LoopADK, LoopLegacy)
}

// DefaultDepthCap bounds delegation depth until the daemon applies the
// configured `delegation.max_depth` (SetDepthCap); it mirrors the config
// default — the operator's hold on nesting — so a second constructor
// could never silently enable it.
const DefaultDepthCap = 1

// New creates the engine adapter. snapFn may be nil.
func New(provStore ProviderStore, st *store.Store, bus *eventbus.Bus, toolProv domain.Provider, snapFn func() registry.Snapshot) *Adapter {
	return &Adapter{
		provStore: provStore, st: st, bus: bus, toolProv: toolProv,
		snapFn: snapFn, depthCap: DefaultDepthCap, loop: LoopADK, effortOpt: DefaultEffortOption,
		cancels: map[string]context.CancelFunc{},
		steers:  NewSteerQueues(),
		models:  map[string]chatGenerator{},
		idGen:   func() string { return fmt.Sprintf("evt-%d-%d", time.Now().UnixNano(), nextID()) },
		newModel: func(ctx context.Context, prov providers.Provider, token, modelID string) (chatGenerator, error) {
			return einoopenai.NewChatModel(ctx, &einoopenai.ChatModelConfig{
				BaseURL: prov.BaseURL,
				APIKey:  token,
				Model:   modelID,
			})
		},
	}
}

var idCounter int64

func nextID() int64 {
	return atomic.AddInt64(&idCounter, 1)
}

// Name identifies the engine.
func (a *Adapter) Name() string { return "eino" }

// RunGoal starts an autonomous run toward req.Goal, streaming TimelineEvents.
// Model precedence: the request's model, else the named agent's, else a
// typed refusal. req.Agent shapes the run (system prompt, tool allowlist,
// delegation grant); req.Context remains unimplemented (run-ownership
// follow-up).
func (a *Adapter) RunGoal(ctx context.Context, req domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	var snap registry.Snapshot
	if a.snapFn != nil {
		snap = a.snapFn()
	}
	in := runInput{systemPrompt: systemPrompt, grant: a.depthCap, maxSteps: req.MaxSteps, reviewOriginalIntentOwner: req.ResearchIntentOwner && !req.ResearchContinuation}
	initializeModelSelection(&in, req)
	if req.SystemPrompt != "" && req.Agent == "" {
		in.systemPrompt = req.SystemPrompt // daemon-composed prompt (GoalRequest.SystemPrompt, json:"-")
	}
	if err := domain.ValidateIntentPlan(req.PlanSteps); err != nil {
		return nil, fmt.Errorf("engine: invalid goal plan: %w", err)
	}
	if err := req.Budget.Validate(); err != nil {
		return nil, fmt.Errorf("engine: invalid execution budget: %w", err)
	}
	if req.Agent != "" {
		spec, ok := snap.Agents[req.Agent]
		if !ok {
			return nil, fmt.Errorf("%w %q (configured: %s)", ErrUnknownAgent, req.Agent, agentList(snap))
		}
		in.agentName = spec.Name
		in.requireToolUse = spec.RequireToolUse
		in.maxOutputTokens = spec.MaxOutputTokens
		in.systemPrompt = spec.SystemPrompt
		if in.systemPrompt == "" && spec.Prompt != "" {
			in.systemPrompt = "(prompt template " + spec.Prompt + ")"
		}
		if req.SystemPrompt != "" {
			// The middleware's composed DYNAMIC sections (Task Analysis,
			// Skills, Context) append to the agent's body — the agent's
			// identity is never replaced.
			in.systemPrompt = strings.TrimSpace(in.systemPrompt) + "\n\n" + req.SystemPrompt
		}
		in.toolAllow = spec.Tools
		in.grant = spec.MaxDepth
		in.reasoningEffort = spec.ReasoningEffort
		if req.Model == "" && spec.Model != "" && !req.FreezeAgentModel {
			req.Model = spec.Model
			in.modelSource = "agent_pin"
		}
	}
	modelRef := req.Model
	if modelRef == "" {
		return nil, fmt.Errorf("engine: no model selected — pass model or configure the agent's model")
	}
	providerName, modelID, found := strings.Cut(modelRef, "/")
	if !found || providerName == "" || modelID == "" {
		return nil, fmt.Errorf("engine: invalid model reference %q (want provider/model-id)", modelRef)
	}
	in.providerName, in.modelID = providerName, modelID
	in.routingRoot = modelRef

	prov, token, err := a.bindRunProvider(ctx, &in, req.ProviderFingerprint, req.BoundModelTier)
	if err != nil {
		return nil, err
	}

	// Create/reuse session + root execution.
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("goal-%d-%d", time.Now().UnixNano(), nextID())
	}
	rootExec, err := a.st.EnsureSession(sessionID, string(domain.SessionTypeResearch))
	if err != nil {
		return nil, err
	}

	// Register the run after its steering gate is ready.
	runCtx, cancel := rootRunContext(req)

	if a.wards != nil && !in.isChild {
		in.wardHost = a.wardHost(sessionID)
		// A hosted root run executes as the ward's agent: the ward's
		// own constitution + layout packet joins the prompt (sticky
		// binding pre-load included — EnsureWard ran before RunGoal).
		if section := activeWardSection(in); section != "" {
			in.systemPrompt = strings.TrimSpace(in.systemPrompt + "\n\n" + section)
		}
	}
	in.skills, in.budget = req.Skills, req.Budget // progressive skills and validated execution limits
	in.parallel = newParallelScope(a.parallelLimit)
	in.partial = &partialOutcome{}
	in.retrieval = a.newSessionRetrieval(runCtx, sessionID, req.Budget)
	in.sessionID, in.execID, in.goal, in.token, in.prov = sessionID, rootExec, req.Goal, token, prov
	events := make(chan domain.TimelineEvent, 64)
	in.initializeGoalControllers(a, events, req.PlanSteps)
	a.registerSteerAdmission(sessionID, cancel, in.admission, in.execID, in.agent())
	go a.run(runCtx, cancel, events, in)
	return events, nil
}

// runLoop is the LEGACY bounded loop for roots and children (the
// hand-rolled ReAct path kept selectable by `engine_loop: legacy` for one
// soak cycle; the ADK twin is runAgent): returns the final answer text
// ("" on failure/cancellation). Children reuse it via the delegate tool
// with their own execution record and wiring.
func (a *Adapter) runLoop(ctx context.Context, events chan domain.TimelineEvent, in runInput) (string, error) {
	s, err := a.prepareRun(ctx, events, in)
	if err != nil {
		return "", err
	}
	emit, chatModel := s.emit, s.chatModel
	telemetry := newExecutionTelemetry(a, events, in, newRunState(in.maxSteps))
	defer telemetry.markClosed()
	in.ids = telemetry.st.ids
	telemetry.phase(ctx, "running")

	// Progress-aware bounded loop (the operator's agentzero shape):
	// soft budget nudges, scoring-window resets, early
	// kill ONLY when the progress tracker says the agent is stuck.
	var tokensIn, tokensOut int64
	var childMsgs []*schema.Message // child's retained conversation (P1-2)
	// What the MODEL saw per tool-call occurrence (call id → contents in
	// order): the legacy root re-reads durable rows, which keep the REAL
	// outputs, so a PostToolUse block's replacement is overlaid from here.
	// Keyed by occurrence because a model may reuse a call id within a run.
	modelFacing := map[string][]string{}
	pendingNudge := "" // the require_tool_use nudge (first completion only) rides the next step
	softBudget, hardBudget, steps := budgetFor(in.maxSteps)
	if in.budget.MaxModelCalls > 0 && in.budget.MaxModelCalls < steps {
		steps = in.budget.MaxModelCalls
	}
	currentStep := -1
	in.chargeReview = reserveLegacyReviewBudget(&currentStep, &steps)
	steering := newLegacySteering(a, in, emit)
	defer steering.settle(ctx)
	chatModel = &telemetryGenerator{inner: a.fallbackModel(in, events, chatModel), tracker: telemetry, beforeInvoke: steering.dispatched}
	tracker := progress.New() // per-run scoring
	for step := 0; step < steps; step++ {
		currentStep = step
		if ctx.Err() != nil {
			return "", a.stopContextRun(ctx, events, in, emit, telemetry, tokensIn, tokensOut)
		}

		// Progress-aware steering (the agentzero shape):
		// 1. Kill only when genuinely stuck (warned + sinking score).
		if tracker.ShouldStop() {
			telemetry.phase(ctx, "failed")
			emit(domain.EventAgentStep, "engine: stopping — agent stuck (progress score "+fmt.Sprint(tracker.Score())+")")
			a.finishRun(ctx, events, in, "failed", "stuck: no progress", tokensIn, tokensOut)
			return "", fmt.Errorf("engine: stuck (score %d after %d iterations)", tracker.Score(), tracker.Iterations())
		}
		// 2. At the soft budget: reset the scoring window when eligible.
		if step > 0 && step%softBudget == 0 {
			if tracker.ShouldExtend(maxExtensions) {
				score := tracker.Score()
				tracker.Extend()
				emit(domain.EventAgentStep, fmt.Sprintf("engine: progress window reset (score %d, window %d; limits unchanged)", score, tracker.Extensions()))
			}
		}
		tracker.Tick()

		// Children receive their delegated task rather than the full transcript.
		var msgs []*schema.Message
		msgs, childMsgs, err = a.buildMessages(ctx, in, childMsgs, modelFacing)
		if err != nil {
			if ctx.Err() != nil {
				return "", a.stopContextRun(ctx, events, in, emit, telemetry, tokensIn, tokensOut)
			}
			telemetry.fail(ctx, err, step)
			emit(domain.EventAgentStep, "engine: "+err.Error())
			a.finishRun(ctx, events, in, "failed", err.Error(), tokensIn, tokensOut)
			return "", err
		}
		// The nudge and accepted user steering ride this request at the safe boundary.
		if msgs, childMsgs, err = steering.beforeRequest(ctx, msgs, childMsgs, &pendingNudge); err != nil {
			telemetry.fail(ctx, err, step)
			emit(domain.EventAgentStep, "engine: "+err.Error())
			a.finishRun(ctx, events, in, "failed", err.Error(), tokensIn, tokensOut)
			return "", err
		}
		// Offer tools on all but the final step: the agent's allowlist
		// plus the delegate tool when this run's depth grant allows. The
		// offered set is ALSO the execution inventory (an allowlist binds
		// execution, not just the menu; the delegate tool is executable).
		var opts []model.Option
		var offered []domain.Tool
		if step < steps-1 && step < hardBudget-1 { // suppress tools only near the absolute ceiling
			offered = a.offeredTools(ctx, events, in)
			if a.needsDelegationReader(in, msgs) {
				offered = append(offered, delegationReader{st: a.st, in: in})
			}
			a.fillLegacyRoster(&in, offered)
			// Inject progress nudges (advisory user messages, not system
			// prompts — the model sees them as steering, not overrides).
			if nudge := tracker.Nudge(step, softBudget, hardBudget); nudge != "" {
				msgs = append(msgs, schema.UserMessage(nudge))
			}
			var toolInfos []*schema.ToolInfo
			for _, t := range offered {
				d := t.Def()
				ti := &schema.ToolInfo{Name: d.Name, Desc: d.Description,
					ParamsOneOf: paramsOneOfFromJSON(d.ParamsJSON)}
				toolInfos = append(toolInfos, ti)
			}
			if len(toolInfos) > 0 {
				opts = append(opts, model.WithTools(toolInfos))
			}
		}

		out, err := chatModel.Generate(ctx, msgs, withOutputLimit(opts, in.maxOutputTokens)...)
		steering.observe(ctx, msgs, err == nil && out != nil)
		if ctx.Err() != nil {
			return "", a.stopContextRun(ctx, events, in, emit, telemetry, tokensIn, tokensOut)
		}
		if err != nil {
			telemetry.fail(ctx, err, step)
			emit(domain.EventAgentStep, "engine: model error: "+err.Error())
			a.finishRun(ctx, events, in, "failed", err.Error(), tokensIn, tokensOut)
			return "", fmt.Errorf("engine: model error: %w", err)
		}
		if out.ResponseMeta != nil && out.ResponseMeta.Usage != nil {
			tokensIn += int64(out.ResponseMeta.Usage.PromptTokens)
			tokensOut += int64(out.ResponseMeta.Usage.CompletionTokens)
		}
		actualProvider, actualModel, _, _ := in.selectedModel()

		if len(out.ToolCalls) == 0 {
			// The guard against narrated tool use (delegation-truthfulness):
			// an agent that declared require_tool_use and answered its
			// FIRST step without tools gets exactly one nudge — the answer
			// stays in the conversation, the instruction rides a user
			// message, and whatever comes next is final.
			if in.requireToolUse && step == 0 && ctx.Err() == nil {
				// Only the FIRST completion: an agent that did tool work
				// and then answers is finishing, not narrating.
				// The nudged answer stays in the transcript as an intent
				// row (ToolCalls "[]") — deliberately NOT a final-answer
				// row: surfaces render tool-free assistant rows as answers,
				// and a narrated non-answer must never pose as one.
				_, _ = a.st.Append(store.Message{
					ID: fmt.Sprintf("msg-nudge-%d-%d", time.Now().UnixNano(), nextID()), SessionID: in.sessionID,
					ExecutionID: in.execID, Role: "assistant", Agent: in.agent(), Content: out.Content, Reasoning: out.ReasoningContent,
					ToolCalls: "[]", Provider: actualProvider, Model: actualModel,
					PromptTokens: usageOrNull(out.ResponseMeta, true), CompletionTokens: usageOrNull(out.ResponseMeta, false),
				})
				emit(domain.EventAgentStep, "engine: "+in.agent()+" answered without using any tools — nudged once (require_tool_use)")
				if in.isChild {
					childMsgs = append(childMsgs, out) // the child sees its own answer before the nudge
				}
				pendingNudge = toolUseNudge
				continue
			}
			// Final answer (with the step's reasoning — the model's
			// thinking for this step, as the chat path stores it).
			out.Content = labelNativeHistoryAnswer(in, out.Content)
			recordFinishReason(in, out)
			_, _ = a.st.Append(store.Message{
				ID: fmt.Sprintf("msg-final-%d-%d", time.Now().UnixNano(), nextID()), SessionID: in.sessionID,
				ExecutionID: in.execID, Role: "assistant", Agent: in.agent(), Content: out.Content, Reasoning: out.ReasoningContent,
				Provider: actualProvider, Model: actualModel,
				PromptTokens: usageOrNull(out.ResponseMeta, true), CompletionTokens: usageOrNull(out.ResponseMeta, false),
			})
			finalizePlan(ctx, in, emit)
			status := completionStatus(in)
			telemetry.phase(ctx, status)
			emit(domain.EventAgentStep, finalStepText(in, out.Content))
			if status == "partial" {
				emit(domain.EventSession, "run completed with partial results")
			} else {
				emit(domain.EventSession, "run completed")
			}
			a.finishRun(ctx, events, in, status, "", tokensIn, tokensOut)
			return out.Content, nil
		}

		// Tool round: persist intent, execute, persist results.
		intentJSON, _ := json.Marshal(out.ToolCalls)
		intentErr := a.appendAssistant(in, "intent", out, string(intentJSON))
		if intentErr != nil {
			return "", a.failLegacyToolIntent(ctx, events, in, telemetry, emit, step, tokensIn, tokensOut, intentErr)
		}
		emit(domain.EventAgentStep, out.Content)
		if in.isChild {
			childMsgs = append(childMsgs, out)
		}

		results := a.legacyToolRound(ctx, events, in, tracker, telemetry, offered, out.ToolCalls)
		for i, tc := range out.ToolCalls {
			content := results[i]
			if !in.isChild && !hasDelegationView(tc.Function.Name) {
				modelFacing[tc.ID] = append(modelFacing[tc.ID], content)
			}
			if in.isChild {
				childMsgs = append(childMsgs, &schema.Message{
					Role: schema.Tool, Content: content, ToolCallID: tc.ID, ToolName: tc.Function.Name,
				})
			}
		}
	}

	// Step bound reached.
	if in.budget.MaxModelCalls > 0 && steps == in.budget.MaxModelCalls {
		telemetry.setTerminationReason("model_call_limit")
	}
	telemetry.phase(ctx, "failed")
	emit(domain.EventSession, "run stopped: step bound reached")
	a.finishRun(ctx, events, in, "failed", "step bound reached", tokensIn, tokensOut)
	return "", fmt.Errorf("engine: step bound reached")
}
