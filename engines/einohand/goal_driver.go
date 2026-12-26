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

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

// driveInput is one run: its scope, the resolved request, the bound model
// (exactly one tool definition) and the run's inventory.
type driveInput struct {
	owner     *domain.TurnScope
	scope     runScope
	req       resolvedRequest
	chat      model.ToolCallingChatModel
	chatFree  model.ToolCallingChatModel // the same model with no tool bound (33: the checkpoint and the final answer)
	provider  providers.Provider
	tools     []domain.Tool
	toolBytes int // measured once for this run’s bound shell definitions
	recall    domain.MemoryRecallContext
	focus     map[string]int64
}

// historyTail bounds the earlier rows sent with the goal (the request guard
// bounds the whole request).
const historyTail = 400

// exitBudget bounds the exit sequence's own context — created AT EXIT,
// never at run start (a run longer than the budget must still write its
// last rows). A variable so a test can shrink it.
var exitBudget = 5 * time.Second

func observeAdmissionFailure(admission domain.Span, owner *domain.TurnScope, err *error) {
	if *err != nil {
		admission.End(*err)
		owner.Finish(domain.Classify(*err))
	}
}

// drive is the loop (design D2): steering → request → model → rows → the
// one tool's calls on the seam → repeat; bounded by steps, model calls and
// cancellation. The exit sequence is the contract: the run becomes
// unreachable (IsLive, Steer), undelivered steering is recorded, a lost
// durable write fails the run, the session-end hook's decisions precede the
// terminal frame, the execution row closes, the terminal frame is LAST,
// the channel closes once.
func (e *Engine) drive(ctx context.Context, in driveInput, run *liveRun) {
	rc := in.scope
	if in.req.child {
		ctx = domain.ChildExecution(ctx)
	}
	defer run.cancel() // a natural end releases the deadline/timeout timer too
	var roundUsed int  // this round's request estimate, for the headroom the tools see
	status, errText, terminal := "failed", "", ""
	calls := 0
	totals := &schemaUsage{}
	var pending []steerEntry
	defer func() {
		delivery := domain.StartPhase(ctx, domain.Delivery)
		var persistenceFailure error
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
			save := domain.StartPhase(ctx, domain.Persistence)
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
			save.End(finishErr)
			persistenceFailure = finishErr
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
		delivery.End(nil)
		outcome := domain.Failed
		switch status {
		case "completed":
			outcome = domain.Success
		case "cancelled":
			outcome = domain.Cancelled
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			outcome = domain.TimedOut
		}
		if persistenceFailure != nil {
			outcome = domain.Failed
		}
		if !in.req.child {
			domain.TurnFrom(ctx).MarkOutcome(outcome)
		}
		in.owner.Finish(outcome)
		close(rc.events)
		run.recordEnd(status, errText, totals) // the delegator's and the supervisor's last read (40)
		run.close()
	}()
	goalRow, ok := e.startRun(ctx, rc, in.req)
	if !ok {
		errText = "goal could not be persisted"
		return
	}
	rc.goalMessageID = goalRow.ID
	e.emitMemoryRecall(ctx, rc, goalRow.ID, in.recall)
	if len(goalRow.Attachments) != 0 {
		in.req.goal = goalRow.ModelText()
	}
	window, err := e.history(ctx, rc, goalRow.Seq)
	if err != nil {
		if ctx.Err() != nil {
			status, terminal = deadlineOrCancel(ctx)
			return
		}
		rc.losses.add("history read", err)
		return
	}
	rows := window.ProviderRows()
	if !in.req.child && len(goalRow.Attachments) == 0 {
		in.focus = store.FocusedReads(in.req.goal, rows)
	}
	history := e.rebuiltHistory(ctx, rc, rows, in)
	if window.Summary != nil {
		history = append([]*schema.Message{schema.AssistantMessage(window.SummaryReference(), nil)}, history...)
	}
	for _, m := range history {
		replay, _ := m.Extra[replayExtra].(*providers.ResponseReplay)
		if !providers.ReplayMatchesBinding(replay, in.provider, in.req.modelID) {
			delete(m.Extra, replayExtra)
		}
	}
	var live []*schema.Message
	var loop progress.Loop
	var decision progress.Decision
	rc.recovery = make(map[*schema.Message]func() string)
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
			in.focus = nil
			rc.goalMessageID = row.ID
			live = append(live, schema.UserMessage(row.ModelText()))
			pending = append(pending, en)
			loop, decision = progress.Loop{}, progress.Decision{}
		}
		for _, n := range run.grants.drain() {
			loop, decision = progress.Loop{}, progress.Decision{}
			granted := min(n, max(0, budgetCeiling-maxSteps)) // a grant past the ceiling is cut to it
			maxSteps += granted
			run.grants.setBound(maxSteps)
			e.emit(ctx, rc, domain.EventAgentStep, fmt.Sprintf("budget: the person granted %d more steps (%d of %d)", granted, maxSteps, budgetCeiling))
		}
		cardStaged := run.surface != nil && run.surface.snapshot != nil
		if decision.Stop && !cardStaged {
			if !run.steers.closeIfIdle() {
				step--
				continue
			}
			if err := e.beginFinishing(run); err != nil {
				status, terminal = deadlineOrCancel(ctx)
				return
			}
			errText, terminal = decision.Note, "run stopped: "+decision.Note
			e.emit(ctx, rc, domain.EventAgentStep, decision.Note)
			return
		}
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
		prompt := domain.StartPhase(ctx, domain.Prompt)
		system := in.req.system
		if !in.req.child {
			rules, err := e.currentWardRules(in.req)
			if err != nil {
				prompt.End(err)
				errText = err.Error()
				e.emit(ctx, rc, domain.EventAgentStep, "engine: "+errText)
				return
			}
			system = withWardRules(rules, system)
		}
		if decision.Note != "" {
			e.emit(ctx, rc, domain.EventAgentStep, decision.Note)
			system = strings.TrimSpace(system + "\n\n" + decision.Note)
		}
		msgs := compose(system, history, in.req.goal, live)
		limit := e.inputLimit(in.provider.Name, in.req.modelID)
		prompt.End(nil)
		msgs = requestMessages(msgs, providers.SendsReasoningBack(in.provider, in.req.modelID))
		msgs = e.clearContext(ctx, in, rc, limit, msgs, in.toolBytes, history, live, requestMeter{step: step - 1, budget: maxSteps, totals: totals, elapsed: time.Since(began)})
		bytes := requestBytes(msgs, nil) + in.toolBytes
		if err := e.checkRequestFor(in.provider.Name, in.req.modelID, in.req.compaction, limit, bytes); err != nil {
			errText = err.Error()
			e.emit(ctx, rc, domain.EventAgentStep, "engine: "+err.Error())
			return
		}
		e.emitContextEstimate(ctx, rc, in.provider.Name, in.req.modelID, limit, bytes)
		roundUsed = compaction.EstimateTokens(bytes) // what a tool adds must fit beside it (S6)
		roundCtx := domain.NextRound(ctx, false)
		callCtx, stop := e.callContext(roundCtx, in.req.modelTimeout)
		e.dispatchSteering(callCtx, rc, pending, false)
		resp, err := observedTurn(callCtx, in.chat, msgs, bytes)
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
			if _, err := e.appendAssistant(roundCtx, rc, resp.Content, callsJSON, resp.ReasoningContent, in.provider.Name, in.req.modelID, usageOf(resp), replayOf(historyReply)); err != nil {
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
		var batch progress.Round
		toolCtx := handskills.WithHeadroom(roundCtx, handskills.Headroom{Limit: limit, Used: roundUsed})
		calls := resp.ToolCalls
		err = domain.RunToolBatch(toolCtx, len(calls), func(i int) func(context.Context) toolResult {
			tc := calls[i]
			run := e.prepareBashRead(rc, in.tools, e.deps.Hooks, tc.Function.Name, tc.Function.Arguments)
			if run == nil {
				return nil
			}
			return func(ctx context.Context) toolResult {
				phase := domain.StartPhase(ctx, domain.ToolCall)
				res := run(ctx)
				phase.EndTool(ctx, res.err != "", len(res.output))
				return res
			}
		}, func(ctx context.Context, i int) toolResult {
			return e.invokeCall(ctx, rc, in, calls[i])
		}, func(ctx context.Context, i int, res toolResult) error {
			tc := calls[i]
			e.recordCall(ctx, rc, tc.ID, res)
			message := &schema.Message{Role: schema.Tool, Content: res.output, ToolCallID: tc.ID, ToolName: res.inner}
			if res.recovery != nil {
				rc.recovery[message] = res.recovery
			}
			live = append(live, message)
			batch.Observe(res.inner, tc.Function.Arguments, res.err, res.output, res.partial)
			return nil
		})
		if err != nil {
			status, terminal = deadlineOrCancel(ctx)
			return
		}
		decision = loop.Finish(batch)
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

// meterLine is the one line the model reads after each step: the step it
// just finished out of the budget, the context estimate of the request it
// is about to get (messages + tool definition, bytes/3 — the input
// guard's measure without its headroom), the output so far, and the
// elapsed time.
func meterLine(step, budget int, requestBytes int, totals *schemaUsage, elapsed time.Duration) string {
	tokens := compaction.EstimateTokens(requestBytes)
	var out int64
	if totals != nil {
		out = totals.completion
	}
	return fmt.Sprintf("[step %d of %d · context ≈ %d tokens · %d out so far · %s]", step, budget, tokens, out, elapsed.Round(time.Second))
}
