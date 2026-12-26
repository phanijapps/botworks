package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// driveInput is one run: its scope, the resolved request, the bound model
// (exactly one tool definition) and the run's inventory.
type driveInput struct {
	scope    runScope
	req      resolvedRequest
	chat     model.ToolCallingChatModel
	provider providers.Provider
	tools    []domain.Tool
}

// historyTail bounds the earlier rows sent with the goal (the request guard
// bounds the whole request).
const historyTail = 400

// exitBudget bounds the exit sequence's own context — created AT EXIT,
// never at run start (a run longer than the budget must still write its
// last rows). A variable so a test can shrink it.
var exitBudget = 5 * time.Second

// drive is the loop (design D2): steering → request → model → rows → the
// one tool's calls on the seam → repeat; bounded by steps, model calls and
// cancellation. The exit sequence is the contract: the run becomes
// unreachable (IsLive, Steer), undelivered steering is recorded, a lost
// durable write fails the run, the session-end hook's decisions precede the
// terminal frame, the execution row closes, the terminal frame is LAST,
// the channel closes once.
func (e *Engine) drive(ctx context.Context, in driveInput, run *liveRun) {
	rc := in.scope
	defer run.cancel() // a natural end releases the deadline/timeout timer too
	status, errText, terminal := "failed", "", ""
	calls := 0
	totals := &schemaUsage{}
	defer func() {
		// ctx-ok: einohand-exit — the last rows and frames must outlive the run's ctx,
		// with a budget that starts HERE, not at run start
		termCtx, stopTerm := context.WithTimeout(context.WithoutCancel(ctx), exitBudget)
		defer stopTerm()
		leftover := run.steers.closeAndDrain()
		e.release(rc.sessionID, run)
		quiet := rc
		quiet.events = nil
		for _, en := range leftover {
			e.steeringOutcome(termCtx, quiet, en, "undelivered")
		}
		if n := rc.losses.count(); n > 0 {
			status, terminal = "failed", ""
			errText = fmt.Sprintf("%d durable write(s) failed; first: %s", n, rc.losses.first())
			e.emit(termCtx, rc, domain.EventAgentStep, "engine: "+errText)
		}
		e.sessionEnd(termCtx, rc, status)
		if e.deps.Store != nil {
			if err := e.deps.Store.FinishExecution(rc.execID, status, errText, totals.prompt, totals.completion); err != nil {
				// the execution row would stay "running" forever: say so, last
				terminal = ""
				e.emit(termCtx, rc, domain.EventAgentStep, "engine: finish execution failed: "+boundTo(err.Error(), 512))
			}
		}
		if terminal != "" {
			e.emit(termCtx, rc, domain.EventSession, terminal)
		}
		close(rc.events)
	}()
	goalRow, ok := e.startRun(ctx, rc, in.req)
	if !ok {
		errText = "goal could not be persisted"
		return
	}
	history := e.history(rc, goalRow.Seq)
	var live []*schema.Message
	var pending []steerEntry
	for step := 1; ; step++ {
		if ctx.Err() != nil {
			status, terminal = deadlineOrCancel(ctx)
			return
		}
		if step > in.req.maxSteps {
			errText, terminal = "step bound reached", "run stopped: step bound reached"
			return
		}
		if in.req.maxCalls > 0 && calls >= in.req.maxCalls {
			errText, terminal = "model call limit reached", "run stopped: model call limit reached"
			return
		}
		for _, en := range run.steers.drain() {
			if _, err := e.appendUserRow(rc, en.text); err != nil {
				rc.losses.add("steering user row", err)
				e.steeringOutcome(ctx, rc, en, "undelivered")
				continue
			}
			live = append(live, schema.UserMessage(en.text))
			pending = append(pending, en)
		}
		msgs := compose(in.req.system, history, in.req.goal, live)
		tools, err := (bashTool{}).Info(ctx)
		if err != nil {
			errText = err.Error()
			return
		}
		if limit := e.inputLimit(in.provider.Name, in.req.modelID); limit > 0 {
			if err := checkRequest(in.req.modelID, limit, msgs, []*schema.ToolInfo{tools}); err != nil {
				errText = err.Error()
				e.emit(ctx, rc, domain.EventAgentStep, "engine: "+err.Error())
				return
			}
		}
		callCtx, stop := e.callContext(ctx, in.req.modelTimeout)
		for _, en := range pending {
			e.steeringOutcome(callCtx, rc, en, "dispatched")
		}
		resp, err := in.chat.Generate(callCtx, msgs)
		calls++
		if err != nil {
			stop()
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				errText = "model timeout"
				e.emit(ctx, rc, domain.EventAgentStep, "engine: model timeout")
				return
			}
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				status, terminal = deadlineOrCancel(ctx)
				return
			}
			errText = err.Error()
			e.emit(ctx, rc, domain.EventAgentStep, "engine: model error: "+boundTo(err.Error(), 512))
			return
		}
		for _, en := range pending {
			e.steeringOutcome(callCtx, rc, en, "confirmed") // before stop(): the outcome's store write needs a live context
		}
		stop()
		pending = nil
		addUsage(totals, usageOf(resp))
		callsJSON := ""
		if len(resp.ToolCalls) > 0 {
			b, _ := json.Marshal(resp.ToolCalls)
			callsJSON = string(b)
		}
		if _, err := e.appendAssistant(rc, resp.Content, callsJSON, in.provider.Name, in.req.modelID, usageOf(resp)); err != nil {
			errText = "persist assistant row: " + err.Error()
			e.emit(ctx, rc, domain.EventAgentStep, "engine: "+errText)
			return
		}
		if strings.TrimSpace(resp.Content) != "" {
			e.emit(ctx, rc, domain.EventAgentStep, resp.Content)
		}
		live = append(live, resp)
		if len(resp.ToolCalls) == 0 {
			status, terminal = "completed", "run completed"
			return
		}
		for _, tc := range resp.ToolCalls {
			res := e.executeCall(ctx, rc, in, tc)
			live = append(live, &schema.Message{Role: schema.Tool, Content: res.output, ToolCallID: tc.ID, ToolName: res.inner})
		}
	}
}

// deadlineOrCancel names how the run's context ended, in the first
// engine's words (a deadline is a failure, a cancel is not).
func deadlineOrCancel(ctx context.Context) (status, terminal string) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "failed", "goal deadline exceeded"
	}
	return "cancelled", "run cancelled"
}

// callContext bounds one model call.
func (e *Engine) callContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return ctx, func() {}
	}
	c, cancel := context.WithTimeout(ctx, timeout)
	return c, cancel
}

// executeCall is one model tool call: only `bash` exists; its arguments
// are parsed strictly; a mediated command goes to the seam under its inner
// name; anything else is a typed refusal the model can read. The result
// row is written BEFORE the frame (durable-first), then the frame.
func (e *Engine) executeCall(ctx context.Context, rc runScope, in driveInput, tc schema.ToolCall) toolResult {
	started := time.Now()
	var res toolResult
	switch name := boundTo(tc.Function.Name, maxToolName); {
	case name != ToolName:
		res = refusalResult(name, CodeNotOffered, fmt.Sprintf("%q is not offered — the one tool is bash", boundTo(name, 120)))
	default:
		res = e.runBash(ctx, rc, in, tc, started)
	}
	res.started = started
	if e.deps.Store != nil {
		rc.losses.add("tool row", func() error {
			_, err := e.appendToolRow(rc, tc.ID, res.inner, res.output)
			return err
		}())
	}
	e.emitToolCall(ctx, rc, res)
	return res
}

// runBash parses the one tool's arguments and resolves the command.
func (e *Engine) runBash(ctx context.Context, rc runScope, in driveInput, tc schema.ToolCall, started time.Time) toolResult {
	args, err := parseBashArgs(tc.Function.Arguments)
	if err != nil {
		return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
	}
	if !Mediated(args.Command) {
		return refusalResult(ToolName, CodeWardRequired, "a plain shell command needs an active ward — `karta ward use NAME` (arrives in change 20); nothing ran")
	}
	cmd, err := Parse(args.Command)
	if err != nil {
		return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
	}
	if args.TimeoutS != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*args.TimeoutS)*time.Second)
		defer cancel()
	}
	return e.dispatch(ctx, rc, in.tools, e.deps.Hooks, cmd, started)
}

// startRun opens the run: the session-start hook, the local-only notice,
// the session event, the goal row, the execution's agent.
func (e *Engine) startRun(ctx context.Context, rc runScope, req resolvedRequest) (store.Message, bool) {
	if e.deps.Store != nil {
		rc.losses.add("execution agent", e.deps.Store.SetExecutionAgent(rc.execID, rc.agent))
	}
	if e.deps.Hooks != nil {
		d, err := e.deps.Hooks.Run(ctx, domain.HookEvent{Event: domain.HookSessionStart, SessionID: rc.sessionID, Payload: map[string]any{"goal": firstLine(req.goal)}})
		if err != nil {
			d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + boundTo(err.Error(), 512)}
		}
		e.emitHookDecision(ctx, rc, domain.HookEvent{Event: domain.HookSessionStart}, d)
	}
	if req.localOnly {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: local-only policy disables shared memory writes")
	}
	e.emit(ctx, rc, domain.EventSession, "goal: "+firstLine(req.goal))
	row, err := e.appendUserRow(rc, req.goal)
	if err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: failed to persist goal: "+err.Error())
		return row, false
	}
	return row, true
}

// sessionEnd runs the session-end hook; its decision frames precede the
// terminal frame. A runner error is a visible warn.
func (e *Engine) sessionEnd(ctx context.Context, rc runScope, status string) {
	if e.deps.Hooks == nil {
		return
	}
	d, err := e.deps.Hooks.Run(ctx, domain.HookEvent{Event: domain.HookSessionEnd, SessionID: rc.sessionID, Payload: map[string]any{"status": status}})
	if err != nil {
		d = domain.HookDecision{Action: domain.HookWarn, Reason: "hook runner error: " + boundTo(err.Error(), 512)}
	}
	e.emitHookDecision(ctx, rc, domain.HookEvent{Event: domain.HookSessionEnd}, d)
}

// history reads the session's rows before the goal row and keeps the most
// recent complete turns: from the last user row within the tail.
func (e *Engine) history(rc runScope, goalSeq int64) []store.Message {
	rows, err := e.deps.Store.Replay(rc.sessionID, 0, int(goalSeq)+1)
	if err != nil {
		rc.losses.add("history read", err)
		return nil
	}
	var before []store.Message
	for _, r := range rows {
		if r.Seq < goalSeq {
			before = append(before, r)
		}
	}
	if len(before) <= historyTail {
		return before
	}
	tail := before[len(before)-historyTail:]
	for i, r := range tail {
		if r.Role == "user" {
			return tail[i:]
		}
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func addUsage(t *schemaUsage, u *schemaUsage) {
	if u != nil {
		t.prompt += u.prompt
		t.completion += u.completion
	}
}

func (e *Engine) inputLimit(providerName, modelID string) int {
	if e.deps.InputBudget == nil {
		return 0
	}
	return e.deps.InputBudget(providerName, modelID)
}
