// The hook seams (hook-runner): where the engine raises lifecycle hooks and
// how every decision reaches the Timeline. The POLICY is the runner's
// (shards/engine/hooks, the exit-code contract); this file only calls it at the
// right moments and emits — constitution rule 4: no silent decisions.
//
//   PreToolUse / PostToolUse  — the tool wrapper (mw_persistence.go), every
//                               executed call on the spine
//   SessionStart / SessionEnd — prepareRun and finishRun, root runs only
//                               (advisory: a block reads as warn)
//   SubagentStop              — the delegation fold-back (delegation.go)
//   PreCompact                — the compaction policy (shards/engine/compaction)

package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	"zbot/shard/engine/retrieval"

	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

const synthesisRecoveryInstruction = "Independent evidence assessment was recorded as sufficient but unverified. Stop exploring and synthesize with citations and uncertainty."

// SetHookRunner wires the hook runner (nil = no hooks: every decision allows).
func (a *Adapter) SetHookRunner(r domain.HookRunner) { a.hooks = r }

// hookText renders the decision line the Timeline carries.
func hookText(ev domain.HookEvent, d domain.HookDecision) string {
	subject := ev.ToolName
	if ev.Event == domain.HookSubagentStop {
		subject, _ = ev.Payload["agent"].(string)
	}
	text := fmt.Sprintf("hook %s", ev.Event)
	if subject != "" {
		text += " " + subject
	}
	text += ": " + string(d.Action)
	if d.Reason != "" {
		text += " — " + d.Reason
	}
	return text
}

// emitHook persists, publishes and streams one hook_decision event
// (attempted-durable-first, the run's attribution; a child's decisions
// surface in the parent's stream as delegation-kind events).
func (a *Adapter) emitHook(ctx context.Context, events chan domain.TimelineEvent, in runInput, ev domain.HookEvent, d domain.HookDecision) {
	text := hookText(ev, d)
	chanKind, kind := domain.EventHookDecision, domain.EventHookDecision
	if in.isChild {
		chanKind = domain.EventDelegation
	}
	evt := domain.TimelineEvent{ID: a.idGen(), SessionID: in.sessionID, ExecutionID: in.execID, Kind: chanKind, Text: text, Agent: in.agent(), Hook: &d}
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": in.agent(), "hook": d, "event": ev.Event})
	_ = a.st.AppendEvent(store.Event{ID: evt.ID, SessionID: in.sessionID, ExecutionID: in.execID, Kind: string(kind), Payload: string(payload)}) //nolint:errcheck // attempted-durable-first (F-15 posture)
	if a.bus != nil {
		_ = a.bus.Publish(context.Background(), evt) //nolint:errcheck // fire-and-forget emit (F-15) // ctx-ok: F-15
	}
	select {
	case events <- evt:
	case <-ctx.Done():
	}
}

// finishRun is the one exit every run goes through: the SessionEnd hook
// (root runs; advisory) and the execution's terminal status.
func (a *Adapter) finishRun(ctx context.Context, events chan domain.TimelineEvent, in runInput, status, errText string, tokensIn, tokensOut int64) {
	if !in.isChild {
		a.runHook(ctx, events, in, domain.HookEvent{Event: domain.HookSessionEnd, SessionID: in.sessionID,
			Payload: map[string]any{"status": status, "tokens_in": tokensIn, "tokens_out": tokensOut}})
	}
	_ = a.st.FinishExecution(in.execID, status, errText, tokensIn, tokensOut)
	if !in.isChild && in.attemptID != nil && *in.attemptID != "" {
		if err := a.st.FinishGoalAttempt(*in.attemptID, status); err != nil {
			a.emitStep(events, in, "engine: could not close the goal attempt")
		}
	}
}

// sessionStart raises SessionStart for a root run (advisory).
func (a *Adapter) sessionStart(ctx context.Context, events chan domain.TimelineEvent, in runInput) {
	if in.isChild {
		return
	}
	a.runHook(ctx, events, in, domain.HookEvent{Event: domain.HookSessionStart, SessionID: in.sessionID, Payload: map[string]any{"goal": firstLine(in.goal)}})
}

// toolInput parses a call's arguments for the hook payload (empty on garbage).
func toolInput(argsJSON string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &m); err != nil {
		return map[string]any{}
	}
	return m
}

// executeTool is THE tool-call seam for both run paths: PreToolUse → the
// call → record + the durable tool row → PostToolUse. A pre-block never
// executes the call (the model sees the reason, recorded like a refusal);
// a post-block replaces the MODEL-FACING result only. Returns what the
// model sees.
func (a *Adapter) executeTool(ctx context.Context, events chan domain.TimelineEvent, in runInput, tracker *progress.Tracker, name, argsJSON, callID string, call func() domain.Result) string {
	if name == readFeedToolName {
		in.historyPolicy.markFeedInspected()
	}
	if in.admission != nil && (in.isChild || name != goalSynthesisReviewTool) {
		release, err := in.admission.enter()
		if err != nil {
			content := "error: " + err.Error()
			tracker.Record(name, argsJSON, err.Error())
			id := a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, content, false, true)
			if hasDelegationView(name) {
				return a.rememberDelegation(id, content, false)
			}
			return content
		}
		defer release()
	}
	ev := domain.HookEvent{Event: domain.HookPreToolUse, SessionID: in.sessionID, ToolName: name, ToolInput: toolInput(argsJSON)}
	preRunner, preDenied := a.delegationPreHookRunner(in, name)
	if preDenied {
		content := "error: delegation source authorization changed; review permissions and retry"
		tracker.Record(name, argsJSON, content)
		id := a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, content, false, true)
		return a.rememberDelegation(id, content, false)
	}
	if d := a.runHookWithRunner(ctx, events, in, ev, preRunner); d.Action == domain.HookBlock {
		content := "error: blocked by hook: " + d.Reason
		if strings.HasPrefix(name, "mcp_") {
			content = store.MCPRefusal
		}
		switch name {
		case "read":
			content = store.WardReadDenied
		case repostToolName:
			content = "error: shared promotion not approved"
		case readFeedToolName:
			content = "error: feed access not approved"
		case "karta_fetch_url":
			content = store.NativeFetchRefusal
		}
		if rootControlRefusal(in, name) {
			content = store.ControlRefusal
		}
		tracker.Record(name, argsJSON, "blocked by hook")
		id := a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, content, false, true) // a pre-block never executed: nothing to deny
		if strings.HasPrefix(name, "mcp_") && a.saveMCPRefusal(ctx, in, id, name, argsJSON) != nil {
			a.emitStep(events, in, "engine: could not persist the MCP refusal")
			return "error: could not persist the MCP refusal"
		}
		if name == "karta_fetch_url" {
			if id == "" || a.saveNativeRefusal(ctx, in, id) != nil {
				a.emitStep(events, in, "engine: could not persist the fetch refusal")
				return "error: could not persist the fetch refusal"
			}
		}
		if name == "read" {
			if err := a.saveWardReadDenial(ctx, in, id, argsJSON); err != nil {
				return "error: could not persist the read refusal"
			}
			return content
		}
		if rootControlRefusal(in, name) {
			if err := a.saveControlRefusal(ctx, in, id, name, argsJSON); err != nil {
				return "error: could not persist the builtin refusal"
			}
		}
		if hasDelegationView(name) {
			return a.rememberDelegation(id, content, false)
		}
		return content
	}
	var res domain.Result
	var ward domain.WardSourceIdentity
	if name == "karta_fetch_url" {
		// Provenance for a native fetch is the ward it ran inside —
		// "unhosted" when no ward is bound (a product may run the
		// engine with the "wards" slot empty; that is a valid state).
		if in.wardHost != nil {
			ward, res.Err = in.wardHost.SourceIdentity()
		} else {
			ward = domain.UnhostedWardSourceIdentity()
		}
	}
	if res.Err == nil {
		if in.isChild && in.parallel != nil && in.parallel.limit > 1 {
			release, err := in.parallel.acquireEffect(ctx, name)
			if err != nil {
				res.Err = err
			} else {
				res = call()
				release()
			}
		} else {
			res = call()
		}
	}
	res, postRunner := a.recheckDelegationBeforeHook(ctx, events, in, name, res)
	if strings.HasPrefix(name, "mcp_") && (res.AfterApproval != nil || res.Delegation != nil) {
		res.AfterApproval, res.Delegation = nil, nil
		res.Err, res.Failed = errors.New("unsupported MCP result"), true
	}
	if errors.Is(res.Err, retrieval.ErrRetrievalDeadline) {
		in.partial.mark("retrieval_deadline_exceeded")
	}
	if errors.Is(res.Err, retrieval.ErrRetrievalAttemptLimit) {
		in.partial.mark("retrieval_attempt_limit")
	}
	// A hook can suppress the reply, but cannot undo an observed write.
	if in.wardWrites != nil && res.WardWrite != "" && res.Err == nil && !res.Failed {
		in.wardWrites.record(res.WardWrite)
	}
	content, errText := res.Output, ""
	if res.Err != nil {
		content, errText = "error: "+res.Err.Error(), res.Err.Error()
	} else if res.Failed {
		errText = "tool operation did not succeed"
	}
	if strings.HasPrefix(name, "mcp_") && (res.Err != nil || res.Failed) {
		content, errText = store.MCPToolFailure, "MCP tool failed"
	}
	if res.Delegation != nil {
		bodyLimit := len(content)
		content += res.Delegation.Advisory + res.Delegation.Receipts
		if res.Delegation.BodyBytes != bodyLimit || !utf8.ValidString(content) || !utf8.ValidString(content[:bodyLimit]) {
			if res.Delegation.FinalizePlan != nil {
				res.Delegation.FinalizePlan(false)
			}
			a.completeDeniedDelegation(ctx, events, in, res.Delegation)
			res.Delegation = nil
			res.AfterApproval = nil
			res.Failed = true
			content = "error: delegation result has invalid text or body boundary"
			errText = "delegation result has invalid text or body boundary"
		}
	}
	if res.AfterApproval == nil {
		tracker.Record(name, argsJSON, errText)
	}
	// Record first; publish the model-facing text after PostToolUse.
	id := ""
	if res.AfterApproval == nil {
		id = a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, content, res.Delegation != nil || name == readDelegationName, false)
		if id == "" {
			if res.Delegation != nil && res.Delegation.FinalizePlan != nil {
				res.Delegation.FinalizePlan(false)
			}
			a.emitStep(events, in, "engine: tool result could not be recorded")
			return "error: could not persist the approved result view"
		}
	}
	ev.Event = domain.HookPostToolUse
	ev.Payload = map[string]any{"output": boundText(content, maxHookReviewBytes), "error": errText}
	var handoff domain.DelegationHandoff
	var encoded string
	if res.Delegation != nil {
		handoff, encoded = delegationView(content, id, res.Delegation, a.delegationCap())
		handoff, encoded = a.addSharedFeedReferences(ctx, in, res.Delegation, handoff, encoded)
		// Hooks can inspect proposed summary, follow-ups and artifacts too.
		// The reference is not usable until the projection is saved below.
		ev.Payload["handoff"] = handoff
	}
	hookDecision := a.runResultHookWithRunner(ctx, events, in, ev, len(content), postRunner)
	if hookDecision.Action == domain.HookBlock {
		blocked := "error: blocked by hook: tool result not approved"
		if strings.HasPrefix(name, "mcp_") {
			blocked = store.MCPRefusal
			if a.saveMCPRefusal(ctx, in, id, name, argsJSON) != nil {
				return "error: could not persist the MCP refusal"
			}
		}
		if name == "read" {
			return a.denyWardReadResult(ctx, events, in, tracker, id, callID, argsJSON, res.AfterApproval != nil)
		}
		if name == readFeedToolName {
			blocked = "error: feed result not approved"
		}
		if name == "karta_fetch_url" {
			blocked = store.NativeFetchRefusal
			if err := a.saveNativeRefusal(ctx, in, id); err != nil {
				a.emitStep(events, in, "engine: could not persist the fetch refusal")
				return "error: could not persist the approved result view"
			}
		}
		if res.AfterApproval != nil {
			blocked = "error: tool action not approved"
			if name == repostToolName {
				blocked = "error: shared promotion not approved"
			}
			tracker.Record(name, argsJSON, "blocked by hook")
			a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, blocked, false, true)
			return blocked
		}
		if hasDelegationView(name) {
			if res.Delegation != nil && res.Delegation.FinalizePlan != nil {
				res.Delegation.FinalizePlan(false)
			}
			view := a.rememberDelegation(id, blocked, false)
			a.completeDeniedDelegation(ctx, events, in, res.Delegation)
			a.publishFinal(ctx, events, in, id, callID, name, view)
			return view
		}
		if rootControlRefusal(in, name) {
			blocked = store.ControlRefusal
			if err := a.saveControlRefusal(ctx, in, id, name, argsJSON); err != nil {
				return "error: could not persist the builtin refusal"
			}
		}
		if name != "karta_fetch_url" && !strings.HasPrefix(name, "mcp_") && !rootControlRefusal(in, name) && id != "" {
			// Store only the fixed refusal, never the rejected result. This lets
			// a later continuation distinguish it from unknown legacy output.
			if err := a.st.SaveDelegationView(id, blocked, false); err != nil {
				return "error: could not persist the tool refusal"
			}
		}
		a.publishFinal(ctx, events, in, id, callID, name, blocked)
		return blocked
	}
	if res.AfterApproval != nil {
		var err error
		content, err = res.AfterApproval()
		if err != nil {
			content = "error: " + err.Error()
			res.Failed = true
			errText = err.Error()
		}
		tracker.Record(name, argsJSON, errText)
		id = a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, content, false, true)
		if id == "" {
			a.emitStep(events, in, "engine: tool action result could not be recorded")
			if name == goalSynthesisReviewTool && in.admission != nil && in.admission.isStopped() {
				return synthesisRecoveryInstruction
			}
			return "error: tool action ran but its result could not be recorded"
		}
	}
	if in.toolEvidence != nil && res.Err == nil && !res.Failed && qualifyingWorkTool(name) {
		in.toolEvidence.Store(true)
	}
	if in.capabilities != nil && res.Err == nil && !res.Failed {
		in.capabilities.record(name)
	}
	if res.Delegation != nil {
		view := a.approveDelegationAfterHook(ctx, events, in, res.Delegation, handoff, id, encoded, content, hookDecision)
		if res.Delegation.FinalizePlan != nil {
			res.Delegation.FinalizePlan(view == encoded)
		}
		if !in.isChild && view == encoded && in.progress != nil {
			in.progress.finding(ctx, res.Delegation.Completion, handoff)
		}
		a.publishFinal(ctx, events, in, id, callID, name, view)
		return view
	}
	if name == readDelegationName {
		// Preserve only what the hook allowed; a range reply never mints
		// another raw-result reference.
		view := a.rememberDelegation(id, content, false)
		a.publishFinal(ctx, events, in, id, callID, name, view)
		return view
	}
	if delegationToolName(name) {
		// Refusals never mint a raw-result reference.
		view := a.rememberDelegation(id, boundText(content, a.delegationCap()), false)
		a.publishFinal(ctx, events, in, id, callID, name, view)
		return view
	}
	if isSessionStateTool(name) {
		// A feed page can contain private peer posts and cannot be stored as
		// the reader's approved view. Other state-tool results are receipts:
		// retain their post-hook view but never make the raw row readable.
		if name == readFeedToolName && res.Err == nil && !res.Failed {
			var args struct {
				Feed string `json:"feed"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.Feed == "" {
				return "error: could not persist the authorized feed page"
			}
			actor := domain.Actor{SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), Orchestrator: in.depth == 0}
			ref, err := a.st.SaveFeedHistoryReference(ctx, actor, id, args.Feed, content)
			if err != nil {
				a.emitStep(events, in, "engine: could not persist the authorized feed page")
				return "error: could not persist the authorized feed page"
			}
			if in.historyPolicy != nil {
				in.historyPolicy.addCurrentFeed(ref, in.historyActors)
			}
			return content
		}
		if id == "" || a.st.SaveDelegationView(id, content, false) != nil {
			a.emitStep(events, in, "engine: could not persist the session-state receipt")
			return "error: could not persist the session-state receipt"
		}
		return content
	}
	// Ordinary tool result: persist the APPROVED model-facing projection now
	// that PostToolUse has settled, so get_message_by_id can later return
	// exactly this (never the raw audit row). On failure the model sees a
	// defined paired error for this exchange: the result stays in the audit,
	// no reference is issued, nothing partial is adopted.
	if strings.HasPrefix(name, "mcp_") && res.Err == nil && !res.Failed && a.mcpAdmission != nil {
		if res.MCPOrigin == nil || res.MCPOrigin.ExternalName != name || (!in.isChild && (in.attemptID == nil || *in.attemptID == "")) || (in.isChild && (in.sourceAttemptID == nil || *in.sourceAttemptID == "" || in.sourceRootID == "")) || in.historyPolicy.recordMCPOrigin(*res.MCPOrigin) != nil {
			content = store.MCPSourceUnavailable
			res.Failed = true
		}
	}
	if res.WardRead && (res.Err != nil || res.Failed) {
		content = store.WardReadFailure
	}
	view, provenanceRecorded := a.rememberApproved(ctx, id, content, name, argsJSON, res, in, events, ward)
	trackGenericChildResult(in, name, id, content, view, provenanceRecorded)
	if strings.HasPrefix(name, "mcp_") && id != "" && view == content && res.Err == nil && !res.Failed {
		in.historyPolicy.addCurrentTool(name, in.historyActors)
	}
	if name == goalSynthesisReviewTool && in.admission != nil && in.admission.isStopped() && view != content {
		// The durable review verdict already closed admission. This fixed,
		// non-sensitive recovery message lets the root synthesize even if the
		// tool's separate approved projection could not be written.
		view = synthesisRecoveryInstruction
	}
	if id != "" && view == content && name == "karta_fetch_url" && res.NativeFetch && in.retrieval != nil && res.Err == nil && !res.Failed && res.SourceCacheable && !res.SourceCached {
		in.retrieval.Approve(argsJSON, content, res.SourceFetchedAt)
	}
	a.publishFinal(ctx, events, in, id, callID, name, view)
	return view
}

// publishFinal streams the tool_call frame for an exchange whose outcome the
// model has now seen: the durable timeline row and the live frame carry the
// MODEL-FACING text (bounded, post-hook), never the raw audit output.
func (a *Adapter) publishFinal(ctx context.Context, events chan domain.TimelineEvent, in runInput, id, callID, name, visible string) {
	if id == "" {
		return
	}
	a.recordAndPublishToolCall(ctx, events, in, id, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: name}}, boundText(visible, a.delegationCap()))
}

func (a *Adapter) emitStep(events chan domain.TimelineEvent, in runInput, text string) {
	evt := domain.TimelineEvent{ID: a.idGen(), SessionID: in.sessionID, ExecutionID: in.execID, Kind: domain.EventAgentStep, Text: text, Agent: in.agent()}
	select {
	case events <- evt:
	default:
	}
}

// boundText keeps the first n bytes of a hook payload value.
func boundText(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
