package einohand

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"zbot/engine/einohand/lib/providers"

	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

// grantQueue is the person's Continue grants for a live run (33): pushed
// by ExtendSteps under the same lock as the closed check, drained by the
// loop before it judges the bound. The bound it reads back is the one the
// loop keeps current.
type grantQueue struct {
	mu      sync.Mutex
	entries []int
	closed  bool
	bound   int
}

func newGrantQueue(bound int) *grantQueue { return &grantQueue{bound: bound} }

func (q *grantQueue) drain() []int {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.entries
	q.entries = nil
	return out
}

func (q *grantQueue) setBound(b int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.bound = b
}

// ExtendSteps grants additional steps to a session's live run — the
// Continue endpoint's seam — and returns the amount actually granted: cut
// to the ceiling's room once the grants still queued are counted. With no
// live run it is the seam's ErrNoLiveRun.
func (e *Engine) ExtendSteps(_ context.Context, sessionID string, additional int) (int, error) {
	if additional < 1 || additional > 200 {
		return 0, fmt.Errorf("einohand: a grant is 1-200 steps")
	}
	e.mu.Lock()
	run := e.runs[sessionID]
	e.mu.Unlock()
	if run == nil {
		return 0, domain.ErrNoLiveRun
	}
	run.grants.mu.Lock()
	defer run.grants.mu.Unlock()
	if run.grants.closed {
		return 0, domain.ErrNoLiveRun
	}
	granted := min(additional, max(0, budgetCeiling-(run.grants.bound+sumInts(run.grants.entries))))
	if granted == 0 {
		return 0, fmt.Errorf("einohand: the run is at the step ceiling (%d)", budgetCeiling)
	}
	run.grants.entries = append(run.grants.entries, granted)
	return granted, nil
}

// Steerer/StepExtender assertion: the engine is both.
var _ interface {
	ExtendSteps(context.Context, string, int) (int, error)
} = (*Engine)(nil)

// The budget (33): the model decides whether to continue. At the step
// bound a tool-free checkpoint asks it to finish or to ask for more steps;
// a grant is cut to the ceiling, every decision is on the Timeline, and
// the run always ends with the model's words.
var budgetCeiling = 96

// BudgetRequestMax bounds what one checkpoint may ask for.
const BudgetRequestMax = 16

const checkpointInstruction = `Checkpoint: the step budget is spent. Reply with exactly one JSON object and nothing else — {"decision":"finish"} to answer now, or {"decision":"continue","additional_iterations":N,"reason":"…"} to ask for up to 16 more steps.`

const finishInstruction = `The step budget is spent and no more steps are granted: answer the person now, in text, from what you have.`

// checkpoint asks the model; it reports the grant asked for (0 = finish),
// the reason, and whether the reply was a decision at all. The request is
// a model call — counted, its usage kept — and passes the context policy.
func (e *Engine) checkpoint(ctx context.Context, in driveInput, rc runScope, history []*schema.Message, live []*schema.Message, pending *[]steerEntry, maxSteps int, began time.Time, calls *int, totals *schemaUsage) (grant int, reason string, ok bool) {
	prompt := domain.StartPhase(ctx, domain.Prompt)
	msgs := compose(in.req.system, history, in.req.goal, live)
	limit := e.inputLimit(in.provider.Name, in.req.modelID)
	msgs = requestMessages(msgs, providers.SendsReasoningBack(in.provider, in.req.modelID))
	msgs = e.clearContext(ctx, in, rc, limit, msgs, 0, history, live, requestMeter{step: maxSteps, budget: maxSteps, totals: totals, elapsed: time.Since(began), instruction: checkpointInstruction})
	prompt.End(nil)
	bytes := requestBytes(msgs, nil)
	if err := e.checkRequestFor(in.provider.Name, in.req.modelID, in.req.compaction, limit, bytes); err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: "+err.Error())
		return 0, "", false
	}
	e.emitContextEstimate(ctx, rc, in.provider.Name, in.req.modelID, limit, bytes)
	roundCtx := domain.NextRound(ctx, false)
	callCtx, stop := e.callContext(roundCtx, in.req.modelTimeout)
	e.dispatchSteering(callCtx, rc, *pending, true)
	resp, err := observedGenerate(callCtx, in.chatFree, msgs, bytes)
	if err == nil {
		remaining := (*pending)[:0]
		for _, entry := range *pending {
			if entry.files.ID != "" {
				e.steeringOutcome(callCtx, rc, entry, "confirmed")
			} else {
				remaining = append(remaining, entry)
			}
		}
		*pending = remaining
	}
	stop()
	*calls++
	if err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "budget: the checkpoint failed: "+boundTo(err.Error(), 512))
		return 0, "", false
	}
	addUsage(totals, usageOf(resp))
	var d struct {
		Decision             string          `json:"decision"`
		AdditionalIterations json.RawMessage `json:"additional_iterations"`
		Reason               string          `json:"reason"`
	}
	body := resp.Content
	if i, j := strings.Index(body, "{"), strings.LastIndex(body, "}"); i >= 0 && j > i {
		body = body[i : j+1]
	}
	if json.Unmarshal([]byte(body), &d) != nil || !strings.EqualFold(strings.TrimSpace(d.Decision), "continue") {
		return 0, "", false
	}
	n, ok := iterationsOf(d.AdditionalIterations)
	if !ok || n < 1 || n > BudgetRequestMax {
		return 0, strings.TrimSpace(d.Reason), true
	}
	return n, strings.TrimSpace(d.Reason), true
}

// iterationsOf reads the asked-for steps as a number, a float the model
// wrote (`8.0`) or a quoted number (`"8"`); anything else is not a number.
func iterationsOf(raw json.RawMessage) (int, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, false
	}
	s = strings.Trim(s, `"`)
	var f float64
	if err := json.Unmarshal([]byte(s), &f); err != nil || f != math.Trunc(f) {
		return 0, false
	}
	return int(f), true
}

// finishNow is the run's last step: a tool-free request with the meter and
// the finish instruction; its reply is the answer. False when the model
// erred or the request cannot fit.
func (e *Engine) finishNow(ctx context.Context, in driveInput, rc runScope, run *liveRun, history []*schema.Message, live []*schema.Message, pending *[]steerEntry, maxSteps int, began time.Time, calls *int, totals *schemaUsage) bool {
	cardStaged := run.surface != nil && run.surface.snapshot != nil
	system, instruction := in.req.system, finishInstruction
	if cardStaged {
		rules, err := e.currentWardRules(in.req)
		if err != nil {
			e.emit(ctx, rc, domain.EventAgentStep, "engine: "+err.Error())
			return false
		}
		system = withWardRules(rules, system)
		instruction = "The result card is staged. Write the complete standalone answer now in text, including the essential findings and caveats."
	}
	prompt := domain.StartPhase(ctx, domain.Prompt)
	msgs := compose(system, history, in.req.goal, live)
	limit := e.inputLimit(in.provider.Name, in.req.modelID)
	msgs = requestMessages(msgs, providers.SendsReasoningBack(in.provider, in.req.modelID))
	msgs = e.clearContext(ctx, in, rc, limit, msgs, 0, history, live, requestMeter{step: maxSteps, budget: maxSteps, totals: totals, elapsed: time.Since(began), instruction: instruction})
	prompt.End(nil)
	bytes := requestBytes(msgs, nil)
	if err := e.checkRequestFor(in.provider.Name, in.req.modelID, in.req.compaction, limit, bytes); err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: "+err.Error())
		return false
	}
	e.emitContextEstimate(ctx, rc, in.provider.Name, in.req.modelID, limit, bytes)
	roundCtx := domain.NextRound(ctx, false)
	callCtx, stop := e.callContext(roundCtx, in.req.modelTimeout)
	e.dispatchSteering(callCtx, rc, *pending, false)
	resp, err := e.finalAnswer(callCtx, in, rc, msgs, bytes, cardStaged)
	if err == nil {
		err = validateAnswer(resp)
	}
	if err == nil {
		err = callCtx.Err()
	}
	stop()
	*calls++
	if err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: final answer: "+boundTo(err.Error(), 512))
		return false
	}
	if err := e.beginFinishing(run); err != nil {
		return false
	}
	if len(*pending) != 0 {
		// ctx-ok: the answer was accepted and its receipts need an independent write budget.
		receiptCtx, stopReceipts := context.WithTimeout(context.WithoutCancel(ctx), exitBudget)
		for _, en := range *pending {
			e.steeringOutcome(receiptCtx, rc, en, "confirmed")
		}
		stopReceipts()
		*pending = nil
	}
	addUsage(totals, usageOf(resp))
	if cardStaged {
		return run.stageSurfaceAnswer(rc, in, resp)
	}
	if _, err := e.appendAssistant(roundCtx, rc, resp.Content, "", resp.ReasoningContent, in.provider.Name, in.req.modelID, usageOf(resp), replayOf(resp)); err != nil {
		e.emit(ctx, rc, domain.EventAgentStep, "engine: persist assistant row: "+err.Error())
		return false
	}
	if strings.TrimSpace(resp.Content) != "" {
		e.emit(ctx, rc, domain.EventAgentStep, resp.Content)
	}
	return true
}

func sumInts(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}
