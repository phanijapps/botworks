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

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/shellroute"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// driveInput is one run: its scope, the resolved request, the bound model
// (exactly one tool definition) and the run's inventory.
type driveInput struct {
	scope    runScope
	req      resolvedRequest
	chat     model.ToolCallingChatModel
	chatFree model.ToolCallingChatModel // the same model with no tool bound (33: the checkpoint and the final answer)
	provider providers.Provider
	tools    []domain.Tool
	recall   domain.MemoryRecallContext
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
	var pending []steerEntry
	defer func() {
		if err := e.beginFinishing(run); err != nil {
			status, terminal = deadlineOrCancel(ctx)
		}
		leftover := append(pending, run.steers.closeAndDrain()...)
		run.grants.mu.Lock()
		run.grants.closed = true
		leftGrants := run.grants.entries
		run.grants.entries = nil
		run.grants.mu.Unlock()
		// the run's `karta` bridge closes before the terminal frame: a
		// script still holding a `karta` call gets exit 4, nothing runs late
		e.closeBridge(rc.execID)
		if rc.files != nil {
			rc.files.close()
		}
		if run.surfaceAnswer == nil && rc.submissionRunID == "" {
			e.release(rc.sessionID, run)
		}
		// the children go first (40): admission closes, what still runs is
		// cancelled and joined, and every completion precedes the terminal
		// frame — nothing of this run outlives it
		if rc.delegator != nil {
			// ctx-ok: einohand-join — the children's join has a budget of its own, started HERE
			joinCtx, stopJoin := context.WithTimeout(context.WithoutCancel(ctx), childJoinBudget)
			rc.delegator.join(joinCtx)
			stopJoin()
			rc.delegator.closeStream() // the terminal frame is LAST: a straggler's frames stop here, its completion still lands on the record
		}
		// ctx-ok: einohand-exit — the last rows and frames must outlive the run's ctx, with a budget that starts HERE — after the children's join, so a slow child cannot starve the terminal frames (40)
		termCtx, stopTerm := context.WithTimeout(context.WithoutCancel(ctx), exitBudget)
		defer stopTerm()
		quiet := rc
		quiet.events = nil
		if len(leftGrants) > 0 {
			e.emit(termCtx, rc, domain.EventAgentStep, fmt.Sprintf("budget: %d granted step(s) arrived after the run's last step — unused", sumInts(leftGrants)))
		}
		for _, en := range leftover {
			e.steeringOutcome(termCtx, quiet, en, en.interruptedStatus())
		}
		if n := rc.losses.count(); n > 0 {
			status, terminal = "failed", ""
			errText = fmt.Sprintf("%d durable write(s) failed; first: %s", n, rc.losses.first())
			e.emit(termCtx, rc, domain.EventAgentStep, "engine: "+errText)
		}
		if !in.req.child {
			e.sessionEnd(termCtx, rc, status) // a child's end is its `delegation_completed`, never the session's (40)
		}
		if e.deps.Store != nil {
			finish := func() error {
				if rc.submissionRunID != "" {
					return e.deps.Store.FinishSubmittedExecution(termCtx, rc.execID, run.attemptID, status, errText, totals.prompt, totals.completion)
				}
				return e.deps.Store.FinishExecution(rc.execID, status, errText, totals.prompt, totals.completion)
			}
			var finishErr error
			if status == "completed" && run.surfaceAnswer != nil && rc.losses.count() == 0 {
				finishErr = e.commitSurface(termCtx, rc, run, totals)
				if finishErr != nil {
					status, terminal, errText = "failed", "run failed", "could not publish result card"
					if storeErr := finish(); storeErr != nil {
						e.emit(termCtx, rc, domain.EventAgentStep, "engine: could not record result card failure: "+boundTo(storeErr.Error(), 512))
					}
				}
			} else {
				if status == "completed" && run.surfaceAnswer != nil {
					status, terminal, errText = "failed", "run failed", "run finalization was incomplete"
				}
				finishErr = finish()
			}
			if err := finishErr; err != nil {
				// the execution row would stay "running" forever: say so, last
				if run.surfaceAnswer == nil {
					terminal = ""
				}
				e.emit(termCtx, rc, domain.EventAgentStep, "engine: finish execution failed: "+boundTo(err.Error(), 512))
			} else if !in.req.child && e.deps.WardRunCompleted != nil {
				if err := e.deps.WardRunCompleted(rc.sessionID, status, time.Now()); err != nil {
					e.emit(termCtx, rc, domain.EventAgentStep, "engine: could not update ward history: "+boundTo(err.Error(), 512))
				}
			}
		}
		if run.surfaceAnswer != nil || rc.submissionRunID != "" {
			e.release(rc.sessionID, run)
		}
		if terminal != "" && !in.req.child {
			e.emit(termCtx, rc, domain.EventSession, terminal)
		}
		close(rc.events)
		run.recordEnd(status, errText, totals) // the delegator's and the supervisor's last read (40)
		run.close()
	}()
	goalRow, ok := e.startRun(ctx, rc, in.req)
	if !ok {
		errText = "goal could not be persisted"
		return
	}
	e.emitMemoryRecall(ctx, rc, goalRow.ID, in.recall)
	if len(goalRow.Attachments) != 0 {
		in.req.goal = goalRow.ModelText()
	}
	history := historyMessages(e.history(rc, goalRow.Seq)) // once per run: stubs stick (39)
	for _, m := range history {
		replay, _ := m.Extra[replayExtra].(*providers.ResponseReplay)
		if !providers.ReplayMatchesBinding(replay, in.provider, in.req.modelID) {
			delete(m.Extra, replayExtra)
		}
	}
	var live []*schema.Message
	began := time.Now()
	maxSteps := in.req.maxSteps
	for step := 1; ; step++ {
		run.step.Store(int64(step)) // what a `karta delegate status` reads of a child (40)
		if ctx.Err() != nil {
			status, terminal = deadlineOrCancel(ctx)
			return
		}
		// the person's words and grants (33): consumed before the bound is
		// judged, so a steer queued before the bound reaches the checkpoint
		// and the final answer too
		for _, en := range run.steers.drain() {
			row, err := e.appendUserRow(ctx, rc, en.text, en.files, en.id)
			if err != nil {
				rc.losses.add("steering user row", err)
				e.steeringOutcome(ctx, rc, en, "undelivered")
				continue
			}
			live = append(live, schema.UserMessage(row.ModelText()))
			pending = append(pending, en)
		}
		for _, n := range run.grants.drain() {
			granted := min(n, max(0, budgetCeiling-maxSteps)) // a grant past the ceiling is cut to it
			maxSteps += granted
			run.grants.setBound(maxSteps)
			e.emit(ctx, rc, domain.EventAgentStep, fmt.Sprintf("budget: the person granted %d more steps (%d of %d)", granted, maxSteps, budgetCeiling))
		}
		cardStaged := run.surface != nil && run.surface.snapshot != nil
		if (cardStaged || step <= maxSteps) && in.req.maxCalls > 0 && calls >= in.req.maxCalls {
			errText, terminal = "model call limit reached", "run stopped: model call limit reached"
			return
		}
		if cardStaged || step > maxSteps {
			// the model decides (33): at the bound a tool-free checkpoint asks
			// finish or continue; the ceiling and a malformed reply end it
			// with a tool-free answer — never a silent stop
			if !cardStaged && maxSteps < budgetCeiling && !in.req.child {
				asked, reason, ok := e.checkpoint(ctx, in, rc, history, live, &pending, maxSteps, began, &calls, totals)
				run.calls.Store(int64(calls))
				if ctx.Err() != nil {
					status, terminal = deadlineOrCancel(ctx)
					return
				}
				if ok && asked > 0 {
					grant := min(asked, budgetCeiling-maxSteps)
					maxSteps += grant
					run.grants.setBound(maxSteps)
					e.emit(ctx, rc, domain.EventAgentStep, fmt.Sprintf("budget: the model asked for %d more steps: %s — granted %d (%d of %d)", asked, reason, grant, maxSteps, budgetCeiling))
					step-- // the checkpoint is a model call, not a budget step
					continue
				}
				e.emit(ctx, rc, domain.EventAgentStep, "budget: the model did not ask for more steps — answering now")
			} else if in.req.child {
				e.emit(ctx, rc, domain.EventAgentStep, fmt.Sprintf("budget: the step budget (%d) is spent — answering now", maxSteps)) // a child asks no one for more (40)
			} else if !cardStaged {
				e.emit(ctx, rc, domain.EventAgentStep, fmt.Sprintf("budget: the ceiling (%d) is reached — answering now", budgetCeiling))
			}
			finished := e.finishNow(ctx, in, rc, run, history, live, &pending, maxSteps, began, &calls, totals)
			run.calls.Store(int64(calls))
			if !finished {
				if ctx.Err() != nil {
					status, terminal = deadlineOrCancel(ctx)
					return
				}
				errText, terminal = "no answer at the step bound", "run stopped: no answer at the step bound"
				if cardStaged {
					errText, terminal = "no final answer for the staged card", "run stopped: no final answer for the staged card"
				}
			} else {
				status, terminal = "completed", "run completed"
			}
			return
		}
		system := in.req.system
		if !in.req.child {
			rules, err := e.currentWardRules(in.req)
			if err != nil {
				errText = err.Error()
				e.emit(ctx, rc, domain.EventAgentStep, "engine: "+errText)
				return
			}
			system = withWardRules(rules, system)
		}
		msgs := compose(system, history, in.req.goal, live)
		limit := e.inputLimit(in.provider.Name, in.req.modelID)
		tools, err := shellToolInfos(ctx)
		if err != nil {
			errText = err.Error()
			return
		}
		msgs = e.clearContext(ctx, in, rc, limit, msgs, tools) // junk cleared before the guard (39)
		if step > 1 {
			// the meter (32, FreeHand style): after every step the next
			// request ends with one line saying where the run stands
			msgs[len(msgs)-1] = metered(msgs[len(msgs)-1], meterLine(step-1, maxSteps, requestBytes(msgs, tools), totals, time.Since(began)))
		}
		if err := e.checkRequestFor(in.provider.Name, in.req.modelID, in.req.compaction, limit, msgs, tools); err != nil {
			errText = err.Error()
			e.emit(ctx, rc, domain.EventAgentStep, "engine: "+err.Error())
			return
		}
		e.emitContextEstimate(ctx, rc, in.provider.Name, in.req.modelID, limit, msgs, tools)
		callCtx, stop := e.callContext(ctx, in.req.modelTimeout)
		e.dispatchSteering(callCtx, rc, pending, false)
		resp, err := in.chat.Generate(callCtx, msgs)
		calls++
		run.calls.Store(int64(calls))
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
		if len(resp.ToolCalls) == 0 {
			if err := e.beginFinishing(run); err != nil {
				status, terminal = deadlineOrCancel(ctx)
				return
			}
		}
		historyReply := surfaceHistoryMessage(resp)
		callsJSON := ""
		if len(historyReply.ToolCalls) > 0 {
			b, _ := json.Marshal(historyReply.ToolCalls)
			callsJSON = string(b)
		}
		staged := len(resp.ToolCalls) == 0 && run.stageSurfaceAnswer(rc, in, resp)
		if !staged {
			if _, err := e.appendAssistant(rc, resp.Content, callsJSON, in.provider.Name, in.req.modelID, usageOf(resp), replayOf(historyReply)); err != nil {
				errText = "persist assistant row: " + err.Error()
				e.emit(ctx, rc, domain.EventAgentStep, "engine: "+errText)
				return
			}
		}
		if !staged && strings.TrimSpace(resp.Content) != "" {
			e.emit(ctx, rc, domain.EventAgentStep, resp.Content)
		}
		live = append(live, historyReply)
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
	case !shellroute.Offered(name):
		res = refusalResult(name, CodeNotOffered, fmt.Sprintf("%q is not offered — available shell tools: %s", boundTo(name, 120), strings.Join(shellroute.Names(), ", ")))
	default:
		res = e.runBash(ctx, rc, in, tc)
		if res.inner == ToolName {
			res.inner = name
		}
	}
	res.started = started
	if e.deps.Store != nil {
		rc.losses.add("tool row", func() error {
			_, err := e.appendToolRow(rc, tc.ID, res.inner, res.output)
			return err
		}())
	}
	record := res
	if res.inner == connectorActionTool && res.err == "" {
		record.output = "Connector action result returned to the calling execution."
	}
	e.emitToolCall(ctx, rc, record)
	return res
}

// runBash parses the one tool's arguments and resolves the command.
func (e *Engine) runBash(ctx context.Context, rc runScope, in driveInput, tc schema.ToolCall) toolResult {
	return e.resolveBash(domain.WithShellRuntime(withCallID(ctx, tc.ID), tc.Function.Name), rc, in.tools, e.deps.Hooks, tc.Function.Arguments) // the call's id names a child it starts (40)
}

// resolveBash is the one path a bash call takes, for the engine's runs and
// for a plane's command tool: strict arguments, the first-token rule, one
// parse, the per-call timeout, then the dispatch under the inner name.
func (e *Engine) resolveBash(ctx context.Context, rc runScope, inv []domain.Tool, hooks domain.HookRunner, argsJSON string) toolResult {
	started := time.Now()
	args, err := parseBashArgs(argsJSON)
	if err != nil {
		return refusalResult(ToolName, CodeInvalidInput, boundTo(err.Error(), 512))
	}
	if !Mediated(args.Command) {
		// a plain command is the `shell` capability's call (20): the product's
		// ward shell, in the run's working directory — no ward required
		payload, _ := json.Marshal(map[string]any{"command": args.Command, "timeout_seconds": args.TimeoutS})
		return e.runInner(ctx, rc, inv, hooks, ShellInner, payload, started)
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
	if cmd.Verb == "connector call" && !cmd.Help {
		rc.actionInvocation = newEventID()
	}
	result := e.dispatch(ctx, rc, inv, hooks, cmd, started)
	if rc.actionInvocation != "" {
		result.eventID = rc.actionInvocation
	}
	return result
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

// history reads the run's own rows before the goal row (its execution's,
// within the session) and keeps the most recent complete turns: from the
// last user row within the tail.
func (e *Engine) history(rc runScope, goalSeq int64) []store.Message {
	rows, err := e.deps.Store.Replay(rc.sessionID, 0, int(goalSeq)+1)
	if err != nil {
		rc.losses.add("history read", err)
		return nil
	}
	var before []store.Message
	for _, r := range rows {
		// this run's execution only (40): a delegated child's rows are its
		// own context, never the parent's history — and the child never
		// reads the parent's
		if r.Seq < goalSeq && r.ExecutionID == rc.execID {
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

// metered returns the last message with the meter line appended — a copy:
// the live message stays what the model wrote and the tool returned.
func metered(last *schema.Message, line string) *schema.Message {
	cp := *last
	cp.Content = strings.TrimRight(cp.Content, "\n") + "\n\n" + line
	return &cp
}

// meterLine is the one line the model reads after each step: the step it
// just finished out of the budget, the context estimate of the request it
// is about to get (messages + tool definition, bytes/3 — the input
// guard's measure without its headroom), the output so far, and the
// elapsed time.
func meterLine(step, budget int, requestBytes int, totals *schemaUsage, elapsed time.Duration) string {
	tokens := (requestBytes + 2) / 3
	var out int64
	if totals != nil {
		out = totals.completion
	}
	return fmt.Sprintf("[step %d of %d · context ≈ %d tokens · %d out so far · %s]", step, budget, tokens, out, elapsed.Round(time.Second))
}
