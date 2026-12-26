package eino

import (
	"context"
	"strings"
	"sync"

	"zbot/zh/domain"
)

// partialOutcome records limits that left work unresolved. The first reason
// is retained; it never upgrades unverified work to a verified outcome.
type partialOutcome struct {
	mu     sync.Mutex
	reason string
}

func (p *partialOutcome) mark(reason string) {
	if p == nil || reason == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reason == "" {
		p.reason = reason
	}
}

func (p *partialOutcome) get() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reason
}

func completionStatus(in runInput) string {
	if !in.isChild && in.partial.get() != "" {
		return "partial"
	}
	return "completed"
}

func finalizePlan(ctx context.Context, in runInput, emit emitFunc) {
	if in.isChild || in.plan == nil {
		return
	}
	if unresolved := in.plan.unresolved(); len(unresolved) > 0 {
		in.partial.mark("plan_incomplete")
		in.plan.cancelOutstanding(ctx)
		emit(domain.EventAgentStep, "engine: unfinished plan steps: "+strings.Join(unresolved, ", "))
	}
	if in.plan.hasCriteria() {
		in.partial.mark("evidence_unverified")
		emit(domain.EventAgentStep, "engine: acceptance criteria remain unverified; treating the result as partial")
	}
}
