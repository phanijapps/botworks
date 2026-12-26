package eino

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/compaction"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

type largeSchemaTool struct{ namedTool }

func (t largeSchemaTool) Def() domain.Def {
	d := t.namedTool.Def()
	d.ParamsJSON = `{"type":"object","properties":{"value":{"type":"string","description":"` + strings.Repeat("schema data ", 500) + `"}}}`
	return d
}

func TestADKRequestBudgetCountsActualToolSchemas(t *testing.T) {
	t.Parallel()
	gen := &scriptedGen{routingGenerator: routingGenerator{}}
	a := newADKDelegating(t, gen, nil)
	a.toolProv = &liveProvider{ts: []domain.Tool{largeSchemaTool{namedTool{name: "schema_probe"}}}}
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 1500 })})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "budget-schemas", Goal: "tiny input", Model: "prov/m1"}))
	if gen.callCount() != 0 {
		t.Fatal("provider was called with an oversized tool schema")
	}
	assertDurableBudgetFailure(t, a, "budget-schemas", 1500, "schema data")
	found := false
	for _, event := range events {
		if event.ExecutionTelemetry != nil && event.ExecutionTelemetry.TerminationReason == "local_context_overflow" {
			found = true
		}
	}
	if !found {
		t.Fatal("local overflow missing from execution telemetry")
	}
}

func TestADKRequestBudgetAfterCompaction(t *testing.T) {
	t.Parallel()
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"budget-tail": {{toolCall: "probe", args: `{}`}, {content: "must not reach provider"}},
	}}}
	a := newADKDelegating(t, gen, nil)
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "probe", out: strings.Repeat("protected tail ", 490)}}}
	a.SetRunOptions(RunOptions{SummarizeAt: 1000, InputBudget: fixedBudget(func(_, _ string) int { return 1500 })})
	sum := &fakeSummarizer{}
	a.SetCompactorFactory(func(_, _ string) domain.Compactor { return &compaction.Service{Summarizer: sum} })
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "budget-tail", Goal: "budget-tail input", Model: "prov/m1"}))
	// The whole history IS the protected newest exchange, so the reclaim
	// pass finds nothing older to summarize and never calls the summarizer;
	// the working history is left unchanged and no compaction is adopted
	// (review finding: a reclaim must never adopt an over-limit result).
	// The guard then reports the irreducible request; no provider call, no
	// tool replay.
	if sum.calls != 0 || gen.callCount() != 1 || len(toolRows(t, a, "budget-tail")) != 1 {
		t.Fatalf("want no summary attempt, one provider call, and one tool call; got %d attempts, %d calls", sum.calls, gen.callCount())
	}
	for _, e := range events {
		if e.Kind == domain.EventCompactionTriggered {
			t.Fatalf("an over-limit candidate was adopted: %+v", e)
		}
	}
	assertDurableBudgetFailure(t, a, "budget-tail", 1500, "protected tail")
}

func TestADKRequestBudgetStillAppliesToBoundedReceipts(t *testing.T) {
	t.Parallel()
	const sid = "budget-receipts"
	var task strings.Builder
	task.WriteString("child-task produce ")
	for i := range 300 {
		fmt.Fprintf(&task, "evidence/record-%03d.md ", i)
	}
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		sid: {
			{toolCall: "ward_use", args: `{"name":"stock-analysis"}`},
			{toolCall: "delegate_researcher", args: fmt.Sprintf(`{"task":%q}`, task.String())},
			{content: "must not reach provider"},
		},
		"child-task": {{content: "small child answer"}},
	}}}
	a := newADKDelegating(t, gen, agentSnap)
	vault := newWardVault(t)
	a.SetWardProvider(vault)
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, id string) int {
		if id == "m-research" {
			return 20000
		}
		return 4500
	})})
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
	if gen.callCount() != 3 {
		t.Fatalf("want two parent calls and one child; got %d", gen.callCount())
	}
	var count int
	for _, row := range toolRows(t, a, sid) {
		if row.ToolName != "delegate_researcher" {
			continue
		}
		view, found, err := a.st.DelegationView(row.ID)
		if err != nil || !found || len(view) > a.delegationCap() || !strings.Contains(view, `"omitted_detail":true`) || strings.Count(row.Content, "✗ not on disk") != 300 {
			t.Fatalf("expected bounded view and complete local receipts, found=%t err=%v", found, err)
		}
		count++
	}
	if count != 1 {
		t.Fatalf("expected one executed fold-back, got %d", count)
	}
	assertDurableBudgetFailure(t, a, sid, 4500, "evidence/record-299.md")
}

// Both paths must check before touching the base model. A nil base would
// panic if the guard were skipped for either API.
func TestRequestBudgetCoversGenerateAndStream(t *testing.T) {
	t.Parallel()
	u := usageModel{name: "test/a", limit: 50}
	msg := schema.UserMessage(strings.Repeat("input", 200))
	if _, err := u.Generate(t.Context(), []*schema.Message{msg}); err == nil || !strings.Contains(err.Error(), "model input budget exceeded") {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := u.Stream(t.Context(), []*schema.Message{msg}); err == nil || !strings.Contains(err.Error(), "model input budget exceeded") {
		t.Fatalf("Stream: %v", err)
	}
}

type rejectingModel struct{ calls int }

func (g *rejectingModel) Generate(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	g.calls++
	if g.calls == 1 {
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "one", Type: "function", Function: schema.FunctionCall{Name: "probe", Arguments: "{}"}}}}, nil
	}
	return nil, errors.New("400 Bad Request: The messages parameter is illegal")
}

func TestADKProvider400IsNotRetriedOrRelabeled(t *testing.T) {
	t.Parallel()
	gen := &rejectingModel{}
	a := newADKDelegating(t, gen, nil)
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 4000 })})
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "probe", out: "small"}}}
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "budget-400", Goal: "short request", Model: "prov/m1"}))
	_, _, status, err := a.st.ExecutionUsage("exec-root-budget-400")
	evts, evErr := a.st.Events("budget-400", "", 100)
	if err != nil || evErr != nil || status != "failed" || gen.calls != 2 || len(toolRows(t, a, "budget-400")) != 1 {
		t.Fatalf("wrong terminal or retry behavior: %s / %d (%v / %v)", status, gen.calls, err, evErr)
	}
	for _, evt := range evts {
		if strings.Contains(evt.Payload, "400 Bad Request") && !strings.Contains(evt.Payload, "model input budget exceeded") {
			return
		}
	}
	t.Fatal("provider 400 was not recorded as such")
}

func assertDurableBudgetFailure(t *testing.T, a *Adapter, session string, limit int, private string) {
	t.Helper()
	execID := "exec-root-" + session
	_, _, status, err := a.st.ExecutionUsage(execID)
	if err != nil || status != "failed" {
		t.Fatalf("expected failed execution, got %s (%v)", status, err)
	}
	evts, err := a.st.Events(session, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, evt := range evts {
		if evt.ExecutionID == execID && strings.Contains(evt.Payload, "model input budget exceeded for prov/m1: estimated") {
			if strings.Contains(evt.Payload, private) || !strings.Contains(evt.Payload, fmt.Sprintf("limit %d", limit)) {
				t.Fatal("budget failure leaked content or omitted its limit")
			}
			return
		}
	}
	t.Fatal("no attributed budget failure appeared in the durable Timeline")
}

// fixedBudget wraps a plain int budget as the error-returning seam the
// adapter takes, for tests that do not exercise configuration errors.
func fixedBudget(f func(provider, model string) int) func(string, string) (int, error) {
	return func(p, m string) (int, error) { return f(p, m), nil }
}

func TestDeniedReclaimLeavesLocalOverflowWithoutToolReplay(t *testing.T) {
	const sid = "budget-denied-reclaim"
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{sid: {{toolCall: "big", args: `{}`}, {content: "must not call provider again"}}}}}
	a := hookedAdapter(t, gen, nil, map[string]registry.HookSpec{"deny-compact": {Event: domain.HookPreCompact, Command: `echo denied >&2; exit 2`}})
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "big", out: strings.Repeat("protected result ", 500)}}}
	sum := &fakeSummarizer{}
	a.SetCompactorFactory(func(_, _ string) domain.Compactor { return &compaction.Service{Summarizer: sum} })
	a.SetRunOptions(RunOptions{SummarizeAt: 400, InputBudget: fixedBudget(func(_, _ string) int { return 1500 })})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
	blocked, overflow := false, false
	for _, event := range events {
		if event.Hook != nil && event.Hook.Action == domain.HookBlock && strings.Contains(event.Text, "PreCompact") {
			blocked = true
		}
		if event.ExecutionTelemetry != nil && event.ExecutionTelemetry.TerminationReason == "local_context_overflow" {
			overflow = true
		}
	}
	if !blocked || !overflow || gen.callCount() != 1 || len(toolRows(t, a, sid)) != 1 || sum.calls != 0 {
		t.Fatalf("blocked=%t overflow=%t model calls=%d tools=%d summaries=%d", blocked, overflow, gen.callCount(), len(toolRows(t, a, sid)), sum.calls)
	}
}
