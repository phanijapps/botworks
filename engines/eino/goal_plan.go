package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// goalPlanController owns one execution's plan and serializes transitions.
type goalPlanController struct {
	mu       sync.Mutex
	a        *Adapter
	events   chan domain.TimelineEvent
	in       runInput
	plan     domain.GoalPlan
	hasSteps bool
}

func (p *goalPlanController) active() bool { return p != nil && p.hasSteps }

func newGoalPlanController(a *Adapter, events chan domain.TimelineEvent, in runInput, steps []domain.IntentPlanStep) *goalPlanController {
	plan := domain.GoalPlan{ExecutionID: in.execID, Revision: 1, Steps: make([]domain.GoalPlanStep, 0, len(steps))}
	for _, step := range steps {
		plan.Steps = append(plan.Steps, domain.GoalPlanStep{ID: step.ID, Task: step.Task, Agent: step.Agent,
			DependsOn: append([]string{}, step.DependsOn...), AcceptanceCriteria: append([]string{}, step.AcceptanceCriteria...), Status: "pending"})
	}
	return &goalPlanController{a: a, events: events, in: in, plan: plan, hasSteps: len(steps) > 0}
}

func (p *goalPlanController) emit(ctx context.Context, kind domain.TimelineEventKind, stepID string, plan domain.GoalPlan) error {
	now := time.Now().UTC()
	event := domain.TimelineEvent{ID: p.a.idGen(), SessionID: p.in.sessionID, ExecutionID: p.in.execID,
		Agent: p.in.agent(), Kind: kind, Timestamp: now, GoalPlan: &domain.GoalPlanEvent{Plan: plan, StepID: stepID}}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if err := p.a.st.AppendEvent(store.Event{ID: event.ID, SessionID: event.SessionID, ExecutionID: event.ExecutionID,
		Kind: string(kind), Payload: string(payload), CreatedAt: now.Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	if p.a.bus != nil {
		_ = p.a.bus.Publish(context.Background(), event) //nolint:errcheck // ctx-ok: persisted update survives cancellation
	}
	if p.in.progress != nil && (len(plan.Steps) > 0 || kind != domain.EventPlanCreated) {
		p.in.progress.planChanged(ctx, plan)
	}
	select {
	case p.events <- event:
	case <-ctx.Done():
	}
	return nil
}

func (p *goalPlanController) create(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.emit(ctx, domain.EventPlanCreated, "", p.plan)
}

// transition validates dependencies and records a complete snapshot before
// accepting the change. A completed lifecycle is not proof of evidence quality.
func (p *goalPlanController) transition(ctx context.Context, id, status, executionID, actor string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	index := -1
	for i := range p.plan.Steps {
		if p.plan.Steps[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("unknown plan step %q", id)
	}
	step := p.plan.Steps[index]
	if actor != "" && step.Agent != "" && step.Agent != actor {
		return fmt.Errorf("step %q is assigned to %s", id, step.Agent)
	}
	if status == "running" {
		if step.Status != "pending" {
			return fmt.Errorf("step %q is %s", id, step.Status)
		}
		for _, dep := range step.DependsOn {
			for _, other := range p.plan.Steps {
				if other.ID == dep && other.Status != "completed" {
					return fmt.Errorf("step %q awaits %q", id, dep)
				}
			}
		}
	} else if step.Status != "running" && (status != "cancelled" || step.Status != "pending") {
		return fmt.Errorf("step %q is not running", id)
	}
	var kind domain.TimelineEventKind
	switch status {
	case "running":
		kind = domain.EventPlanStepStarted
	case "completed":
		kind = domain.EventPlanStepCompleted
	case "failed":
		kind = domain.EventPlanStepFailed
	case "cancelled":
		kind = domain.EventPlanStepCancelled
	default:
		return fmt.Errorf("invalid step status %q", status)
	}
	next := p.plan
	next.Steps = append([]domain.GoalPlanStep(nil), p.plan.Steps...)
	next.Revision++
	next.Steps[index].Status = status
	if actor != "" && next.Steps[index].Agent == "" {
		next.Steps[index].Agent = actor
	}
	if executionID != "" {
		next.Steps[index].ExecutionID = executionID
	}
	if err := p.emit(ctx, kind, id, next); err != nil {
		return err
	}
	p.plan = next
	return nil
}

func (p *goalPlanController) cancelOutstanding(ctx context.Context) {
	p.mu.Lock()
	var ids []string
	for _, step := range p.plan.Steps {
		if step.Status == "pending" || step.Status == "running" {
			ids = append(ids, step.ID)
		}
	}
	p.mu.Unlock()
	for _, id := range ids {
		_ = p.transition(ctx, id, "cancelled", "", "") //nolint:errcheck // preserve already durable states if persistence fails
	}
}

func (p *goalPlanController) unresolved() []string {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var ids []string
	for _, step := range p.plan.Steps {
		if step.Status != "completed" {
			ids = append(ids, step.ID)
		}
	}
	return ids
}

func (p *goalPlanController) hasCriteria() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, step := range p.plan.Steps {
		if len(step.AcceptanceCriteria) > 0 {
			return true
		}
	}
	return false
}

func (p *goalPlanController) attach(ctx context.Context, id, executionID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.plan
	next.Steps = append([]domain.GoalPlanStep(nil), p.plan.Steps...)
	for i := range next.Steps {
		if next.Steps[i].ID == id && next.Steps[i].Status == "running" {
			next.Steps[i].ExecutionID = executionID
			next.Revision++
			if err := p.emit(ctx, domain.EventPlanUpdated, id, next); err != nil {
				return err
			}
			p.plan = next
			return nil
		}
	}
	return fmt.Errorf("step %q is not running", id)
}

// revise permits pending work to change, while preserving the recorded
// meaning and status of steps that have already started.
func (p *goalPlanController) revise(ctx context.Context, proposed []domain.IntentPlanStep) error {
	if len(proposed) == 0 {
		return fmt.Errorf("a revised plan must have at least one step")
	}
	if err := domain.ValidateIntentPlan(proposed); err != nil {
		return err
	}
	for _, step := range proposed {
		if step.Agent == "" || step.Agent == "root" {
			continue
		}
		if p.a.snapFn == nil {
			return fmt.Errorf("agent %q is not delegatable", step.Agent)
		}
		spec, ok := p.a.snapFn().Agents[step.Agent]
		if !ok || registry.IsSystemAgent(step.Agent) || spec.Description == "" {
			return fmt.Errorf("agent %q is not delegatable", step.Agent)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	existing := make(map[string]domain.GoalPlanStep, len(p.plan.Steps))
	for _, step := range p.plan.Steps {
		existing[step.ID] = step
	}
	steps := make([]domain.GoalPlanStep, 0, len(proposed))
	retained := make(map[string]bool, len(proposed))
	for _, proposedStep := range proposed {
		old, found := existing[proposedStep.ID]
		if found && len(old.AcceptanceCriteria) > 0 && !slices.Equal(old.AcceptanceCriteria, proposedStep.AcceptanceCriteria) {
			return fmt.Errorf("cannot remove or rewrite acceptance criteria for step %q", old.ID)
		}
		if found && old.Status != "pending" {
			if old.Task != proposedStep.Task || old.Agent != proposedStep.Agent || !slices.Equal(old.DependsOn, proposedStep.DependsOn) || !slices.Equal(old.AcceptanceCriteria, proposedStep.AcceptanceCriteria) {
				return fmt.Errorf("cannot rewrite started step %q", old.ID)
			}
			steps = append(steps, old)
		} else {
			steps = append(steps, domain.GoalPlanStep{ID: proposedStep.ID, Task: proposedStep.Task, Agent: proposedStep.Agent,
				DependsOn: append([]string{}, proposedStep.DependsOn...), AcceptanceCriteria: append([]string{}, proposedStep.AcceptanceCriteria...), Status: "pending"})
		}
		retained[proposedStep.ID] = true
	}
	for _, step := range p.plan.Steps {
		if (step.Status != "pending" || len(step.AcceptanceCriteria) > 0) && !retained[step.ID] {
			return fmt.Errorf("cannot remove started step %q", step.ID)
		}
	}
	next := p.plan
	next.Steps, next.Revision = steps, next.Revision+1
	if err := p.emit(ctx, domain.EventPlanUpdated, "", next); err != nil {
		return err
	}
	p.plan = next
	return nil
}

func (d delegateTool) plannedParams(fallback string) string {
	if !d.parent.plan.active() || d.parent.isChild {
		return fallback
	}
	if d.target == "" {
		return `{"type":"object","properties":{"agent":{"type":"string"},"task":{"type":"string"},"step_id":{"type":"string","description":"goal plan step ID"}},"required":["agent","task","step_id"]}`
	}
	return `{"type":"object","properties":{"task":{"type":"string"},"step_id":{"type":"string","description":"goal plan step ID"}},"required":["task","step_id"]}`
}

func (d delegateTool) beginPlannedChild(id, agent string, status *string) (func(), error) {
	if !d.parent.plan.active() || d.parent.isChild {
		return func() {}, nil
	}
	if err := d.parent.plan.transition(d.ctx, id, "running", "", agent); err != nil {
		return nil, err
	}
	return func() {
		if d.ctx.Err() != nil {
			*status = "cancelled"
		}
		_ = d.parent.plan.transition(d.ctx, id, *status, "", agent) //nolint:errcheck // persisted previous state survives an update failure
	}, nil
}

func (d delegateTool) attachPlannedChild(id, executionID string) error {
	if !d.parent.plan.active() || d.parent.isChild {
		return nil
	}
	return d.parent.plan.attach(d.ctx, id, executionID)
}

type goalPlanTool struct{ plan *goalPlanController }

func (goalPlanTool) Def() domain.Def {
	return domain.Def{Name: "karta_plan_step", Description: "Start, complete or fail a root-owned goal-plan step. Completion records work status, not factual verification.",
		ParamsJSON: `{"type":"object","properties":{"step_id":{"type":"string"},"action":{"type":"string","enum":["start","complete","fail"]}},"required":["step_id","action"]}`}
}

type goalPlanUpdateTool struct{ plan *goalPlanController }

func (goalPlanUpdateTool) Def() domain.Def {
	return domain.Def{Name: "karta_plan_update", Description: "Revise pending goal-plan steps; started or completed work cannot be rewritten or removed.", ParamsJSON: `{"type":"object","properties":{"steps":{"type":"array","maxItems":64,"items":{"type":"object","properties":{"id":{"type":"string"},"task":{"type":"string"},"agent":{"type":"string"},"depends_on":{"type":"array","items":{"type":"string"}},"acceptance_criteria":{"type":"array","items":{"type":"string"}}},"required":["id","task","depends_on","acceptance_criteria"]}}},"required":["steps"]}`}
}

func (t goalPlanUpdateTool) Exec(ctx context.Context, args string) domain.Result {
	var input struct {
		Steps []domain.IntentPlanStep `json:"steps"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return domain.Result{Err: err}
	}
	if err := t.plan.revise(ctx, input.Steps); err != nil {
		return domain.Result{Err: err}
	}
	return domain.Result{Output: "goal plan updated"}
}

func (t goalPlanTool) Exec(ctx context.Context, args string) domain.Result {
	var input struct {
		StepID string `json:"step_id"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return domain.Result{Err: err}
	}
	status := map[string]string{"start": "running", "complete": "completed", "fail": "failed"}[input.Action]
	if status == "" {
		return domain.Result{Err: fmt.Errorf("unknown plan action %q", input.Action)}
	}
	if err := t.plan.transition(ctx, input.StepID, status, "", "root"); err != nil {
		return domain.Result{Err: err}
	}
	return domain.Result{Output: "plan step " + input.StepID + " is " + status}
}
