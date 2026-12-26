package eino

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

// baselineGenerator adds a controlled provider delay without making network calls.
type baselineGenerator struct {
	routingGenerator
	mu        sync.Mutex
	intervals [][2]time.Time
	delay     time.Duration
}

type baselineSource struct{}

func (baselineSource) Def() domain.Def {
	return domain.Def{Name: "baseline_source", Description: "Offline source fixture", ParamsJSON: `{"type":"object","properties":{"source":{"type":"string"}}}`}
}

func (baselineSource) Exec(ctx context.Context, args string) domain.Result {
	select {
	case <-time.After(20 * time.Millisecond):
	case <-ctx.Done():
		return domain.Result{Err: ctx.Err()}
	}
	if strings.Contains(args, "unavailable") {
		return domain.Result{Err: errors.New("fixture source unavailable")}
	}
	return domain.Result{Output: "fixture source evidence"}
}

func TestGoalExecutionBaselineSourceGap(t *testing.T) {
	t.Parallel()
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"baseline source root": {{toolCall: "baseline_source", args: `{"source":"available"}`},
			{toolCall: "baseline_source", args: `{"source":"unavailable"}`}, {content: "partial fixture"}},
	}}
	a := newADKDelegating(t, g, agentSnap)
	a.toolProv = &liveProvider{ts: []domain.Tool{baselineSource{}}}
	start := time.Now()
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "baseline-source-gap", Goal: "baseline source root", Model: "prov/m1"}))
	rows, err := a.st.Replay("baseline-source-gap", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	covered, missing := 0, 0
	for _, row := range rows {
		if row.Role != "tool" || row.ToolName != "baseline_source" {
			continue
		}
		if strings.Contains(row.Content, "fixture source evidence") {
			covered++
		}
		if strings.Contains(row.Content, "fixture source unavailable") {
			missing++
		}
	}
	if covered != 1 || missing != 1 {
		t.Fatalf("expected one available and one unavailable source, got %d/%d", covered, missing)
	}
	t.Logf("wall=%s source_attempts=%d evidence_coverage=%d/2 unavailable=%d", time.Since(start), covered+missing, covered, missing)
}

func (g *baselineGenerator) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	child := false
	for _, msg := range msgs {
		if msg.Role == schema.User && strings.HasPrefix(msg.Content, "baseline child") {
			child = true
			break
		}
	}
	if child {
		start := time.Now()
		delay := g.delay
		if delay == 0 {
			delay = 25 * time.Millisecond
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		g.mu.Lock()
		g.intervals = append(g.intervals, [2]time.Time{start, time.Now()})
		g.mu.Unlock()
	}
	return g.routingGenerator.Generate(ctx, msgs, opts...)
}

// This exercises three sibling calls in one provider response. The timing is
// reported rather than asserted, so this fixture remains useful after scheduling changes.
func TestGoalExecutionBaseline(t *testing.T) {
	t.Parallel()
	g := &baselineGenerator{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"baseline root": {{toolCall: "delegate_researcher", args: `{"task":"baseline child one"}`, extra: []fakeGenStep{
			{toolCall: "delegate_researcher", args: `{"task":"baseline child two"}`},
			{toolCall: "delegate_researcher", args: `{"task":"baseline child three"}`},
		}}, {content: "baseline complete"}},
		"baseline child": {{content: "fixture finding"}},
	}}}
	a := newADKDelegating(t, g, agentSnap)
	start := time.Now()
	var first time.Duration
	completed := 0
	var tokensIn, tokensOut int64
	for event := range mustRun(t, a, domain.GoalRequest{SessionID: "baseline", Goal: "baseline root", Model: "prov/m1"}) {
		if event.Delegation != nil && event.Delegation.Status != "" {
			completed++
			if first == 0 {
				first = time.Since(start)
			}
			tokensIn += event.Delegation.TokensIn
			tokensOut += event.Delegation.TokensOut
		}
	}
	elapsed := time.Since(start)
	if completed != 3 || len(g.intervals) != 3 {
		t.Fatalf("expected three completed child calls, got %d events and %d calls", completed, len(g.intervals))
	}
	t.Logf("wall=%s first_child=%s child_calls=%d child_tokens=%d/%d", elapsed, first, len(g.intervals), tokensIn, tokensOut)
	for i, interval := range g.intervals {
		t.Logf("child %d provider start=%s end=%s duration=%s", i+1, interval[0].Sub(start), interval[1].Sub(start), interval[1].Sub(interval[0]))
	}
}
