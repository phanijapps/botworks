// The persistence middleware (engine-adk-spine): the durable-first rows
// the legacy loop writes per step, from the ADK hooks — the assistant
// intent row after a tool-calling model response (AfterModelRewriteState,
// which runs inside the model call before its event reaches the driver,
// so the row lands before anything streams), and the tool row + tool_call
// event from the tool-call wrapper (execute → progress record → emit, the
// legacy order). The driver persists the final/nudge rows itself: only it
// knows whether a tool-free response is THE answer.
//
// Refusals live here too: a call the legacy loop's execOffered would have
// refused — a name outside the inventory (hallucinated), or any call once
// tools are withdrawn near the ceiling or on a tool-less run — gets the
// typed error text as its result, is recorded with the tracker and
// surfaces as a tool_call row/event exactly like an executed call.

package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

type persistenceMW struct {
	adk.BaseChatModelAgentMiddleware
	a         *Adapter
	ctx       context.Context
	events    chan domain.TimelineEvent
	in        runInput
	st        *runState
	emit      emitFunc
	telemetry *executionTelemetry
	// extras are engine-provided tools outside the user's plane (the
	// offload reader); they are offered and executed like the rest.
	extras               []domain.Tool
	inventoryOverride    []domain.Tool
	useInventoryOverride bool
}

func (m *persistenceMW) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	m.st.ids.bindCompletedBatch(state.Messages)
	return ctx, state, nil
}

func (m *persistenceMW) AfterModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if n := len(state.Messages); n > 0 {
		last := state.Messages[n-1]
		// Tool round: persist the intent before any tool executes.
		if last.Role == schema.Assistant && len(last.ToolCalls) > 0 {
			intentJSON, _ := json.Marshal(last.ToolCalls)
			if err := m.a.appendAssistant(m.in, "intent", last, string(intentJSON)); err != nil {
				return ctx, state, fmt.Errorf("persist tool intent: %w", err)
			}
			m.st.ids.beginBatch(last)
			m.emit(domain.EventAgentStep, last.Content)
			// Remember name → call ID so a refusal (which the ADK hands
			// to the unknown-tool handler without the ID) pairs its row.
			m.st.pendingMu.Lock()
			m.st.pendingIDs = map[string][]string{}
			for _, tc := range last.ToolCalls {
				key := tc.Function.Name + "\x00" + tc.Function.Arguments
				m.st.pendingIDs[key] = append(m.st.pendingIDs[key], tc.ID)
			}
			m.st.pendingMu.Unlock()
			if m.in.parallel != nil && m.in.parallel.limit > 1 {
				m.st.round = newToolRound(last.ToolCalls, m.in.parallel.limit)
			}
		}
	}
	return ctx, state, nil
}

// WrapInvokableToolCall runs every call through execute — the compiled
// node's tool objects are only name slots, the LIVE inventory decides
// (legacy parity: the loop rebuilt its inventory per step). An endpoint
// error never surfaces to the ADK, which would fail the run; the legacy
// loop showed the model an "error: …" result instead.
func (m *persistenceMW) WrapInvokableToolCall(_ context.Context, endpoint adk.InvokableToolCallEndpoint, tCtx *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	return func(ctx context.Context, argsJSON string, _ ...tool.Option) (string, error) {
		return m.execute(ctx, tCtx.Name, argsJSON, tCtx.CallID, endpoint), nil
	}, nil
}

// unknownHandler routes names the compiled node does not know (hallucinated,
// or appeared mid-run) through the same live-inventory round.
func (m *persistenceMW) unknownHandler() func(context.Context, string, string) (string, error) {
	return func(ctx context.Context, name, input string) (string, error) {
		return m.execute(ctx, name, input, m.st.pendingID(name, input), nil), nil
	}
}

// execute is the legacy execOffered round against the live inventory,
// through THE tool-call seam (PreToolUse → the call → record + row →
// PostToolUse, hooks.go): withdrawn near the ceiling → the typed
// ErrToolNotOffered text as the result; otherwise the tool's output or its
// error as "error: …". Every outcome is recorded with the tracker and
// surfaces as a tool_call row + event, exactly like the legacy loop.
func (m *persistenceMW) execute(ctx context.Context, name, argsJSON, callID string, endpoint adk.InvokableToolCallEndpoint) string {
	if m.st.round != nil {
		release, err := m.st.round.enter(ctx, callID, func(queued, cancelled bool) { m.queueEvent(ctx, name, argsJSON, callID, queued, cancelled) })
		if err != nil {
			if ctx.Err() != nil {
				return "error: " + err.Error()
			}
			return m.a.executeTool(ctx, m.events, m.in, m.st.tracker, name, argsJSON, callID, func() domain.Result { return domain.Result{Err: err} })
		}
		defer release()
	}
	ctx = withToolCallID(ctx, callID)
	if m.telemetry != nil {
		m.telemetry.startTool(ctx)
		defer m.telemetry.finishTool(ctx)
	}
	return m.a.executeTool(ctx, m.events, m.in, m.st.tracker, name, argsJSON, callID, func() domain.Result {
		switch {
		case m.st.suppress:
			// Near the ceiling the inventory is withdrawn; a hallucinated
			// call is refused exactly like an unoffered name.
			return domain.Result{Err: fmt.Errorf("%w: %q", ErrToolNotOffered, name)}
		case strings.HasPrefix(name, "delegate_") && !m.offeredName(name) && name != dispatchDelegateTool:
			// A hallucinated delegation tool: the typed refusal names what IS
			// offered (the spec's "lists configured agents").
			return domain.Result{Err: fmt.Errorf("%w: %q (delegation tools offered: %s)", ErrToolNotOffered, name, strings.Join(m.delegationToolNames(), ", "))}
		case name == dispatchDelegateTool && m.a.loop == LoopADK && m.a.delegationGranted(m.in):
			// The legacy dispatch name on the spine: an alias for prompts that
			// still call it (the per-agent tools are what is advertised).
			return m.a.dispatchDelegate(ctx, m.events, m.in, argsJSON)
		case endpoint != nil && m.st.foreign[name]:
			// A middleware-injected tool (the skill middleware's `skill`) is not
			// part of the user's plane: run its own endpoint. Its error (an
			// unknown skill) becomes the model-facing text like any tool error.
			out, err := endpoint(ctx, argsJSON)
			return domain.Result{Output: out, Err: err}
		default:
			call := func() domain.Result {
				offered, wardReads := m.liveInventory()
				return execOffered(ctx, offered, name, argsJSON, m.in.retrieval, m.in.wardHost, wardReads)
			}
			if m.in.isChild && m.in.parallel != nil && m.in.parallel.limit > 1 {
				return m.in.parallel.guardWrite(m.in, name, argsJSON, call)
			}
			return call() // the LIVE plane (empty → not offered)
		}
	})
}

// inventory is the executable plane at call time: the user's live tools
// plus the engine's extras (the offload reader).
func (m *persistenceMW) inventory() []domain.Tool {
	offered, _ := m.liveInventory()
	return offered
}

// liveInventory is inventory() WITH the ward plane the list was built
// from, so execution recognises a ward read by identity against the same
// values the model was offered (reviewer P2-10) — one build, one plane,
// never a write to the shared m.in.
func (m *persistenceMW) liveInventory() (offered, wardReads []domain.Tool) {
	if m.useInventoryOverride {
		return m.inventoryOverride, wardPlane(m.in.wardHost).Read
	}
	offered, wardReads = m.a.liveInventory(m.ctx, m.events, m.in)
	return append(offered, m.extras...), wardReads
}

func (m *persistenceMW) offeredName(name string) bool {
	for _, t := range m.inventory() {
		if t.Def().Name == name {
			return true
		}
	}
	return false
}

// delegationToolNames lists the delegation tools on the plane (the
// per-agent `delegate_<agent>` tools; the dispatch name on the legacy loop).
func (m *persistenceMW) delegationToolNames() []string {
	var names []string
	for _, t := range m.inventory() {
		if n := t.Def().Name; strings.HasPrefix(n, "delegate_") {
			names = append(names, n)
		}
	}
	return names
}
