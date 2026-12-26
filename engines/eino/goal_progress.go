package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

type goalProgressController struct {
	mu     sync.Mutex
	a      *Adapter
	events chan domain.TimelineEvent
	in     runInput
	state  domain.GoalProgress
}

func (in *runInput) initializeGoalControllers(a *Adapter, events chan domain.TimelineEvent, steps []domain.IntentPlanStep) {
	in.admission = &goalAdmission{}
	in.progress = newGoalProgressController(a, events, *in)
	in.plan = newGoalPlanController(a, events, *in, steps)
}

func newGoalProgressController(a *Adapter, events chan domain.TimelineEvent, in runInput) *goalProgressController {
	return &goalProgressController{a: a, events: events, in: in, state: domain.GoalProgress{ExecutionID: in.execID, Revision: 1, Findings: []domain.ProvisionalFinding{}, Unresolved: []domain.UnresolvedRequirement{}}}
}

func (p *goalProgressController) create(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.emit(ctx, p.state)
}

func (p *goalProgressController) hasUnverifiedRequirements() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Exact excerpts establish provenance, not whether a source actually
	// supports a claim. Never upgrade them into a verified requirement.
	return p.state.Truncated || len(p.state.Unresolved) > 0
}

func (p *goalProgressController) emit(ctx context.Context, state domain.GoalProgress) error {
	if p.in.attemptID != nil {
		state.AttemptID = *p.in.attemptID
	}
	now := time.Now().UTC()
	event := domain.TimelineEvent{ID: p.a.idGen(), SessionID: p.in.sessionID, ExecutionID: p.in.execID, Agent: p.in.agent(), Kind: domain.EventGoalProgress, Timestamp: now, GoalProgress: &state}
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if err := p.a.st.AppendEvent(store.Event{ID: event.ID, SessionID: event.SessionID, ExecutionID: event.ExecutionID, Kind: string(event.Kind), Payload: string(raw), CreatedAt: now.Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	if p.a.bus != nil {
		_ = p.a.bus.Publish(context.Background(), event) //nolint:errcheck // ctx-ok: F-15 persisted progress survives cancellation
	}
	select {
	case p.events <- event:
	case <-ctx.Done():
	}
	return nil
}

func (p *goalProgressController) planChanged(ctx context.Context, plan domain.GoalPlan) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.state
	next.Revision++
	next.Unresolved = make([]domain.UnresolvedRequirement, 0)
	previous := make(map[string]domain.UnresolvedRequirement, len(p.state.Unresolved))
	for _, requirement := range p.state.Unresolved {
		previous[requirement.StepID+"\x00"+requirement.Criterion] = requirement
	}
	for _, step := range plan.Steps {
		status := step.Status
		if status == "completed" {
			status = "unverified"
		}
		for _, criterion := range step.AcceptanceCriteria {
			if len(next.Unresolved) == 128 {
				next.Truncated = true
				break
			}
			requirement := domain.UnresolvedRequirement{StepID: step.ID, Criterion: criterion, Status: status}
			if old, ok := previous[step.ID+"\x00"+criterion]; ok && (old.Status == "evidence_attached" || old.Status == "missing" || old.Status == "conflicting" || old.Status == "unavailable") {
				requirement = old
			}
			next.Unresolved = append(next.Unresolved, requirement)
		}
	}
	if p.emit(ctx, next) == nil {
		p.state = next
	}
}

func (p *goalProgressController) assess(ctx context.Context, stepID, criterion, status string, refs []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.state
	next.Unresolved = append([]domain.UnresolvedRequirement(nil), p.state.Unresolved...)
	for i, requirement := range next.Unresolved {
		if requirement.StepID == stepID && requirement.Criterion == criterion {
			if requirement.Status == "conflicting" && status != "conflicting" {
				return fmt.Errorf("conflicting evidence requires explicit resolution")
			}
			next.Revision++
			next.Unresolved[i].Status = status
			next.Unresolved[i].EvidenceRefs = append([]string(nil), refs...)
			if err := p.emit(ctx, next); err != nil {
				return err
			}
			p.state = next
			return nil
		}
	}
	return fmt.Errorf("unknown plan requirement")
}

func (p *goalProgressController) finding(ctx context.Context, completion *domain.DelegationPayload, handoff domain.DelegationHandoff) {
	if p == nil || completion == nil || handoff.Outcome == "BLOCKED" || handoff.Response.Summary == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.state
	next.Revision++
	next.Findings = append([]domain.ProvisionalFinding(nil), p.state.Findings...)
	if len(next.Findings) == 64 {
		next.Findings = next.Findings[1:]
		next.Truncated = true
	}
	status := "provisional"
	if handoff.Outcome == "FAILED" || handoff.Outcome == "CANCELLED" {
		status = "unavailable"
	}
	next.Findings = append(next.Findings, domain.ProvisionalFinding{ExecutionID: completion.ExecutionID, Agent: completion.ChildAgent, Summary: handoff.Response.Summary, Status: status, Ref: handoff.Response.Ref})
	if p.emit(ctx, next) == nil {
		p.state = next
	}
}
