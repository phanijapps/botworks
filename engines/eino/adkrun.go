// The ADK run path (engine-adk-spine): a run executes as ONE
// adk.ChatModelAgent under adk.Runner; the engine's concerns are the
// middlewares (tool plane at agent construction, budget, persistence,
// usage) and this driver, which translates the runner's event stream
// into the durable-first timeline the legacy loop emits. Terminal states
// are decided here — the ADK calls no hook on error termination.

package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/skill"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// runAgent returns the final answer, or an empty answer after failure.
func (a *Adapter) runAgent(ctx context.Context, events chan domain.TimelineEvent, in runInput) (string, error) {
	s, err := a.prepareRun(ctx, events, in)
	if err != nil {
		return "", err
	}
	seed, summary, err := a.seedMessages(ctx, in)
	if err != nil {
		if ctx.Err() != nil {
			return "", a.failSeedContext(ctx, s, in, err)
		}
		s.emit(domain.EventAgentStep, "engine: "+err.Error())
		a.finishRun(ctx, s.events, in, "failed", err.Error(), 0, 0)
		return "", err
	}
	st := newRunState(in.maxSteps)
	if in.budget.MaxModelCalls > 0 && in.budget.MaxModelCalls < st.steps {
		st.steps = in.budget.MaxModelCalls
	}
	in.chargeReview = reserveADKReviewBudget(st)
	s.telemetry = newExecutionTelemetry(a, events, in, st)
	defer func() { s.telemetry.markClosed() }()
	s.telemetry.phase(ctx, "running")
	in.ids = st.ids
	// Every run's prompt carries the roster marker (15): a persona composed
	// with one already has it; an agent's body (an agent-named root, a
	// delegated child) gets it appended, so the roster rendered at the step
	// names exactly what that run offers — children included.
	if a.caps != nil && !strings.Contains(in.systemPrompt, domain.ToolRosterMarker) {
		in.systemPrompt = strings.TrimSpace(in.systemPrompt + "\n\n" + domain.ToolRosterMarker)
	}
	offered, dropped, collided := a.inventory(ctx, events, in)
	if line := a.reportDrops(st, dropped, collided); line != "" {
		s.emit(domain.EventAgentStep, line)
	}
	base := baseModelOf(a.fallbackModel(in, events, s.chatModel))
	input := seed
	for attempt := 0; ; attempt++ {
		final, err := a.runOnce(ctx, s, in, base, input, summary, st, offered)
		if err != nil {
			return "", err // the failure path already described + finished itself
		}
		if ctx.Err() != nil {
			// Cancelled while the model answered: never record that answer
			// as the run's success (the legacy loop's post-Generate check).
			return "", a.failRun(ctx, s, in, st, ctx.Err())
		}
		// The guard against narrated tool use (delegation-truthfulness):
		// an agent that declared require_tool_use and answered its FIRST
		// step without tools gets exactly one nudge. On the ADK a tool-free
		// completion IS the terminal state, so the nudge is a continuation
		// run seeded with [history, answer, nudge] under the same execution.
		if attempt == 0 && in.requireToolUse && st.outputs == 1 {
			// The nudged answer stays in the transcript as an intent row
			// (ToolCalls "[]") — deliberately NOT a final-answer row.
			if err := a.appendAssistant(in, "nudge", final, "[]"); err != nil {
				return "", a.failRun(ctx, s, in, st, err)
			}
			s.emit(domain.EventAgentStep, "engine: "+in.agent()+" answered without using any tools — nudged once (require_tool_use)")
			input = append(append(append([]*schema.Message{}, seed...), final), schema.UserMessage(toolUseNudge))
			if !in.isChild {
				// A root's nudge rides ONE call (legacy parity); tracked by
				// identity — the user may type the same words.
				st.stripMsg = input[len(input)-1]
			}
			continue
		}
		final.Content = labelNativeHistoryAnswer(in, final.Content)
		if err := a.appendAssistant(in, "final", final, ""); err != nil {
			return "", a.failRun(ctx, s, in, st, err)
		}
		recordFinishReason(in, final)
		finalizePlan(ctx, in, s.emit)
		status := completionStatus(in)
		s.telemetry.phase(ctx, status)
		s.emit(domain.EventAgentStep, finalStepText(in, final.Content))
		if status == "partial" {
			s.emit(domain.EventSession, "run completed with partial results")
		} else {
			s.emit(domain.EventSession, "run completed")
		}
		tokensIn, tokensOut := st.usage()
		a.finishRun(ctx, s.events, in, status, "", tokensIn, tokensOut)
		return final.Content, nil
	}
}

// runOnce drives one agent run end to end and returns the terminal
// (tool-free) assistant message, or an error after describing the
// failure on the stream and finishing the execution.
func (a *Adapter) runOnce(ctx context.Context, s *runSetup, in runInput, base model.BaseModel[*schema.Message], input []*schema.Message, summary string, st *runState, offered []domain.Tool) (*schema.Message, error) {
	// The continuation run inherits the REMAINING iteration budget (the
	// legacy ceiling counts every model call of the run, nudged or not).
	remaining := st.steps - st.calls
	if remaining <= 0 {
		return nil, a.failRun(ctx, s, in, st, adk.ErrExceedMaxIterations)
	}
	// The input budget is a configuration fact about the model: a window
	// too small for the reserve fails the run here, named, before any call.
	limit, err := a.resolveInputBudget(in)
	if err != nil {
		return nil, a.failRun(ctx, s, in, st, err)
	}
	// Slice 1 — the context-budget middlewares (operator decisions D3/D4/D5)
	// and the engine-provided tools they need on the plane.
	// `tools: []` is an explicit no-tools inventory (slice 0's invariant):
	// no engine extras either — nothing to cap, nothing to load.
	noTools := in.toolAllow != nil && len(in.toolAllow) == 0
	var extras []domain.Tool
	if a.needsDelegationReader(in, input) {
		extras = append(extras, delegationReader{st: a.st, in: in})
	}
	// Session state: every run with a state backend gets the four feed tools.
	// The actor is derived from the run (depth 0 = orchestrator), never from
	// arguments. An explicit `tools: []` still denies them: the extras are
	// gated by the inherited allowlist like every other tool.
	if !noTools && a.stateFor != nil {
		actor := domain.Actor{SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), Orchestrator: in.depth == 0}
		// Session-state tools obey the inherited allowlist like ward and MCP
		// tools; they are not plumbing and never bypass an explicit deny.
		publish := func(ev domain.TimelineEvent) {
			if a.bus != nil {
				_ = a.bus.Publish(ctx, ev) //nolint:errcheck // fire-and-forget emit (F-15) // ctx-ok: F-15
			}
		}
		set := sessionStateToolSet(a.stateFor(in.sessionID), actor, s.emit, a.excerptVerifier(in), publish, a.onStateMutation)
		// get_message_by_id shares the actor/emit base and the same allowlist
		// gate; it is mounted once here for every run with a state backend.
		set = append(set, getMessageTool{base: &sessionStateTools{actor: actor, emit: s.emit}, reader: a.st, orch: actor.Orchestrator, session: in.sessionID})
		if in.toolAllow != nil {
			set = filterWardTools(set, in.toolAllow)
		}
		extras = append(extras, set...)
	}
	budget := &budgetMW{st: st, emit: s.emit}
	persist := &persistenceMW{a: a, ctx: ctx, events: s.events, in: in, st: st, emit: s.emit, extras: extras, telemetry: s.telemetry}
	dispatch := &steeringDispatch{a: a, in: in, pending: make(map[*schema.Message]steeringEntry)}
	defer dispatch.settle(ctx)
	usage := &usageMW{st: st, effort: in.reasoningEffort, opt: a.effortOpt, name: in.providerName + "/" + in.modelID, limit: limit, outputLimit: in.maxOutputTokens, invoked: in.modelInvoked, telemetry: s.telemetry, steering: dispatch}
	// The ONE reclaim pass (thin bridge over the kernel policy in
	// shards/engine/compaction behind domain.Compactor). It is ordered AFTER
	// budgetMW so it sees the refreshed tool inventory and the transient
	// nudge, and BEFORE usageMW's send guard — the same composed payload the
	// guard measures. Target in the guard's units, clamped below the limit.
	var reclaim *reclaimMW
	if a.compactorFor != nil {
		reclaim = &reclaimMW{
			a: a, ctx: ctx, events: s.events, in: in, emit: s.emit,
			comp:   a.compactorForRun(in),
			target: a.reclaimTarget(in, limit), limit: limit, summary: a.summaryCap(limit),
		}
	}
	// Hook order = composition order. Steering comes FIRST: a queued user
	// message is injected as a real user turn before anything else looks at
	// the state, so budget, reclaim and the guard all size the request
	// WITH the steer. Exact tool results are retained; persistence and
	// budget compose the final state (the
	// budget's nudge is the last message); reclaim rewrites that final
	// state in place before the send guard.
	steer := &steerMW{queues: a.steers, session: in.sessionID, queue: steerQueueKey(in.sessionID, in.admission), emit: s.emit, in: in, onlyRoot: true, dispatch: dispatch,
		persist: func(msgs []steeringEntry) error {
			return a.st.AppendSteering(ctx, steeringBatch(in, msgs))
		}}
	handlers := []adk.ChatModelAgentMiddleware{steer}
	handlers = append(handlers, persist, budget)
	if reclaim != nil {
		handlers = append(handlers, reclaim)
	}
	// Skills on demand only when the analysis RAN: a nil list means no
	// analysis (bypass/failure) — no skill tool, as the bodies path had no
	// skills section; a non-empty-or-empty-but-non-nil list offers the
	// recommendations (empty = every provisioned skill, decision D3).
	skillTool := false
	if a.opts.ProgressiveSkills && a.snapFn != nil && !noTools && in.skills != nil {
		skillTool = true
		name := skillToolName
		sk, err := skill.NewMiddleware(ctx, &skill.Config{Backend: &scopedSkillBackend{snap: a.snapFn, allow: in.skills}, SkillToolName: &name})
		if err != nil {
			return nil, a.failRun(ctx, s, in, st, fmt.Errorf("skill middleware: %w", err))
		}
		handlers = append(handlers, sk) // injects the `skill` tool at BeforeAgent (foreign to the plane: passed through)
	}
	handlers = append(handlers, usage)

	// The prompt's roster is rendered from everything this step offers —
	// the plane, the engine's extras and the skill tool — the same list the
	// model gets (15). prepareRun made sure the prompt carries the marker;
	// a roster names what is offered and nothing else.
	if a.caps != nil {
		all := append(append([]domain.Tool{}, offered...), extras...)
		if skillTool {
			all = append(all, skillRosterTool{})
		}
		in.systemPrompt = domain.WithRoster(in.systemPrompt, all, a.caps.For(domain.PlaneResearch))
	}
	toolsForNode := einoTools(append(append([]domain.Tool{}, offered...), extras...))
	if len(toolsForNode) == 0 {
		toolsForNode = []tool.BaseTool{placeholderTool{}} // see placeholderTool
	}
	// The model-facing inventory is re-derived every call from the LIVE
	// registry/ward/MCP state (the legacy loop rebuilt its tool list per
	// step: a mid-run ward entry changes the delegate tool's description,
	// a newly probed MCP server adds tools, an empty plane advertises
	// nothing). The compiled node's tools are only name slots: every call
	// is executed against the live inventory (persistenceMW.execute), and
	// names that appeared since the node was compiled reach the same path
	// through the unknown-tool handler. Tool infos the middlewares add
	// themselves (the skill tool) are kept, not replaced.
	compiled := map[string]bool{}
	for _, t := range toolsForNode {
		if info, err := t.Info(ctx); err == nil {
			compiled[info.Name] = true
		}
	}
	budget.refresh = func(state *adk.ChatModelAgentState) {
		if st.suppress {
			return
		}
		// A live inventory change (a reserved-prefixed MCP tool probed
		// mid-run, a roster hot-reload) reports only what is newly dropped.
		if _, dropped, collided := a.inventory(ctx, s.events, in); len(dropped)+len(collided) > 0 {
			if line := a.reportDrops(st, dropped, collided); line != "" {
				s.emit(domain.EventAgentStep, line)
			}
		}
		if st.foreign == nil {
			// First call: whatever the middlewares added beyond the compiled
			// inventory (the skill tool) is theirs — kept, never re-derived.
			st.foreign = map[string]bool{}
			for _, info := range state.ToolInfos {
				if info != nil && !compiled[info.Name] {
					st.foreign[info.Name] = true
				}
			}
		}
		var infos []*schema.ToolInfo
		for _, t := range einoTools(persist.inventory()) {
			if info, err := t.Info(ctx); err == nil {
				infos = append(infos, info)
			}
		}
		for _, info := range state.ToolInfos {
			if info != nil && st.foreign[info.Name] {
				infos = append(infos, info)
			}
		}
		state.ToolInfos = infos
	}
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:          in.agent(),
		Description:   "Karta run",
		Instruction:   in.systemPrompt,
		Model:         base,
		GenModelInput: genModelInput(summary),
		ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{
			Tools:               toolsForNode,
			ExecuteSequentially: in.parallel == nil || in.parallel.limit <= 1,
			UnknownToolsHandler: persist.unknownHandler(),
		}},
		MaxIterations: remaining, // the run's absolute ceiling, less the calls already made
		Handlers:      handlers,
	})
	if err != nil {
		return nil, a.failRun(ctx, s, in, st, err)
	}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent})
	iter := runner.Run(ctx, input)
	var final *schema.Message
	for {
		evt, ok := iter.Next()
		if !ok {
			break
		}
		if evt.Err != nil {
			return nil, a.failRun(ctx, s, in, st, evt.Err)
		}
		if evt.Output == nil || evt.Output.MessageOutput == nil {
			continue
		}
		msg, err := evt.Output.MessageOutput.GetMessage()
		if err != nil {
			return nil, a.failRun(ctx, s, in, st, err)
		}
		if msg.Role != schema.Assistant {
			continue // tool results already surfaced through the wrapper
		}
		st.outputs++
		if len(msg.ToolCalls) == 0 {
			final = msg
		}
	}
	if final == nil {
		// No answer landed inside the iteration ceiling.
		return nil, a.failRun(ctx, s, in, st, adk.ErrExceedMaxIterations)
	}
	return final, nil
}

// failRun describes a failed/cancelled run on the stream and finishes
// the execution — the legacy loop's terminal texts, by cause.
func (a *Adapter) failRun(ctx context.Context, s *runSetup, in runInput, st *runState, err error) error {
	tokensIn, tokensOut := st.usage()
	if s.telemetry != nil {
		s.telemetry.fail(ctx, err, st.calls)
	}
	var stuck errStuck
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		message := deadlineMessage(in)
		s.emit(domain.EventSession, message)
		a.finishRun(ctx, s.events, in, "failed", message, tokensIn, tokensOut)
		return fmt.Errorf("engine: %s: %w", message, context.DeadlineExceeded)
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		// Cancelled while the model answered: never record that answer
		// as the run's success.
		s.emit(domain.EventSession, "run cancelled")
		a.finishRun(ctx, s.events, in, "cancelled", "", tokensIn, tokensOut)
		return fmt.Errorf("engine: cancelled: %w", err)
	case errors.As(err, &stuck):
		s.emit(domain.EventAgentStep, "engine: stopping — agent stuck (progress score "+fmt.Sprint(stuck.score)+")")
		a.finishRun(ctx, s.events, in, "failed", "stuck: no progress", tokensIn, tokensOut)
		return stuck
	case errors.Is(err, adk.ErrExceedMaxIterations):
		s.emit(domain.EventSession, "run stopped: step bound reached")
		a.finishRun(ctx, s.events, in, "failed", "step bound reached", tokensIn, tokensOut)
		return fmt.Errorf("engine: step bound reached: %w", err)
	default:
		s.emit(domain.EventAgentStep, "engine: model error: "+err.Error())
		a.finishRun(ctx, s.events, in, "failed", err.Error(), tokensIn, tokensOut)
		return fmt.Errorf("engine: model error: %w", err)
	}
}

// genModelInput composes the model's input exactly as the legacy loop
// did: the system prompt, the compaction summary under it, then the
// run's messages. Custom rather than the ADK default so prompts
// containing braces (JSON examples) are never template-formatted.
func genModelInput(summary string) adk.GenModelInput {
	return func(_ context.Context, instruction string, input *adk.AgentInput) ([]*schema.Message, error) {
		msgs := make([]*schema.Message, 0, len(input.Messages)+2)
		if instruction != "" {
			msgs = append(msgs, schema.SystemMessage(instruction))
		}
		if summary != "" {
			msgs = append(msgs, schema.SystemMessage(summary))
		}
		return append(msgs, input.Messages...), nil
	}
}

// rowsToMessages converts history rows (user/assistant/tool) into the
// model's message shapes — assistant intent rows keep their tool calls.
func rowsToMessages(rows []store.Message) []*schema.Message {
	return rowsToMessagesOverlay(rows, nil)
}

// rowsToMessagesOverlay is rowsToMessages with what the MODEL saw per
// tool-call OCCURRENCE overlaid (call id → contents in order): the legacy
// root re-reads durable rows, which keep the REAL outputs, so a PostToolUse
// block's replacement is applied here — by occurrence, since a model may
// reuse a call id within a run (an allowed result must never inherit an
// earlier block, nor the reverse).
func rowsToMessagesOverlay(rows []store.Message, modelFacing map[string][]string) []*schema.Message {
	seen := map[string]int{}
	msgs := make([]*schema.Message, 0, len(rows))
	for _, m := range rows {
		switch m.Role {
		case "user":
			msgs = append(msgs, schema.UserMessage(m.Content))
		case "assistant":
			am := &schema.Message{Role: schema.Assistant, Content: m.Content}
			if m.ToolCalls != "" {
				_ = json.Unmarshal([]byte(m.ToolCalls), &am.ToolCalls)
			}
			msgs = append(msgs, am)
		case "tool":
			content := m.Content
			if q := modelFacing[m.ToolCallID]; !hasDelegationView(m.ToolName) && seen[m.ToolCallID] < len(q) {
				content = q[seen[m.ToolCallID]] // what the model saw for THIS occurrence
				seen[m.ToolCallID]++
			}
			msgs = append(msgs, &schema.Message{Role: schema.Tool, Content: content, ToolCallID: m.ToolCallID, ToolName: m.ToolName})
		}
	}
	return msgs
}

// emitCompaction persists, publishes and streams a compaction_triggered
// event with its stats (attempted-durable-first, the run's attribution).
func (a *Adapter) emitCompaction(ctx context.Context, events chan domain.TimelineEvent, in runInput, stats *domain.CompactionStats) {
	text := fmt.Sprintf("context summarized in-run (chars/4 estimate): %d → %d tokens (%d → %d messages)", stats.TokensBefore, stats.TokensAfter, stats.MessagesBefore, stats.MessagesAfter)
	chanKind, kind := domain.EventCompactionTriggered, domain.EventCompactionTriggered
	if in.isChild {
		chanKind = domain.EventDelegation
	}
	evt := domain.TimelineEvent{ID: a.idGen(), SessionID: in.sessionID, ExecutionID: in.execID, Kind: chanKind, Text: text, Agent: in.agent(), Compaction: stats}
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": in.agent(), "compaction": stats})
	_ = a.st.AppendEvent(store.Event{ID: evt.ID, SessionID: in.sessionID, ExecutionID: in.execID, Kind: string(kind), Payload: string(payload)}) //nolint:errcheck // attempted-durable-first (F-15 posture)
	if a.bus != nil {
		_ = a.bus.Publish(context.Background(), evt) //nolint:errcheck // fire-and-forget emit (F-15) // ctx-ok: F-15
	}
	select {
	case events <- evt:
	case <-ctx.Done():
	}
}

// reportDrops formats the reserved-name / wire-name report for what has not
// been reported yet in this run ("" when nothing new); it remembers what it
// reported.
func (a *Adapter) reportDrops(st *runState, dropped []domain.Tool, collided []string) string {
	if st.reportedDrops == nil {
		st.reportedDrops = map[string]bool{}
	}
	var names []string
	for _, t := range dropped {
		if n := t.Def().Name; !st.reportedDrops["tool:"+n] {
			st.reportedDrops["tool:"+n] = true
			names = append(names, n)
		}
	}
	var agents []string
	for _, n := range collided {
		if !st.reportedDrops["agent:"+n] {
			st.reportedDrops["agent:"+n] = true
			agents = append(agents, n)
		}
	}
	var parts []string
	if len(names) > 0 {
		parts = append(parts, "engine: tools with the reserved "+reservedToolPrefix+" prefix are not offered: "+strings.Join(names, ", "))
	}
	if len(agents) > 0 {
		parts = append(parts, "engine: agents without their own delegation tool (name not verbatim-safe or colliding; reachable as "+dispatchDelegateTool+"): "+strings.Join(agents, ", "))
	}
	return strings.Join(parts, "\n")
}
