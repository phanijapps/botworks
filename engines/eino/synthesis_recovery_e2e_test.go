package eino

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/shard/engine/synthesis"
	"zbot/zh/domain"
)

type recoveryResearchModel struct{ calls int }

func (m *recoveryResearchModel) Generate(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.calls++
	if m.calls == 1 {
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "search-call", Type: "function", Function: schema.FunctionCall{Name: "fake_search", Arguments: `{}`}}}}, nil
	}
	return nil, errors.New("fixture provider unavailable")
}

type recoverySynthesisModel struct {
	calls, tools int
	input        string
}

func (m *recoverySynthesisModel) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	m.calls++
	m.tools += len(defs)
	for _, msg := range messages {
		m.input += msg.Content
	}
	return providers.ChatResponse{Message: providers.ChatMessage{Content: "A partial answer."}, FinishReason: "stop"}, nil
}
func TestResearchFailureRecoversUsingOnlySavedEvidence(t *testing.T) {
	original := &recoveryResearchModel{}
	a := newADKDelegating(t, original, nil)
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "prov", Type: "openai-compatible", BaseURL: "http://localhost:1/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	a.provStore = ps
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "fake_search", out: "Approved public source evidence."}}}
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "recover-e2e", Goal: "Find the public fact", Model: "prov/m1", PlanSteps: []domain.IntentPlanStep{{ID: "source", Task: "Find source", AcceptanceCriteria: []string{"Check second source"}}}}))
	_ = events
	attempt, err := a.st.LatestRecoverableAttempt("recover-e2e")
	if err != nil || attempt == nil {
		t.Fatalf("missing attempt: %+v %v", attempt, err)
	}
	savedRows := toolRows(t, a, "recover-e2e")
	if len(savedRows) != 1 {
		t.Fatalf("research tools: %d", len(savedRows))
	}
	fake := &recoverySynthesisModel{}
	service := &synthesis.Service{Store: a.st, Providers: ps, Completer: fake, AuthorizeReuse: func(string, string, []store.SynthesisEvidence) error { return nil }, DispatchModel: func(_ context.Context, _, _ string, _ []store.SynthesisEvidence, p providers.Provider, _ string, _ bool, call func(providers.Provider, string) error, commit func() error) error {
		if err := call(p, ""); err != nil {
			return err
		}
		return commit()
	}, CommitEvidence: func(_ context.Context, m store.Message, event store.Event, in, out int64, _ []store.SynthesisEvidence) error {
		return a.st.CommitSynthesis(m, event, in, out)
	}}
	id, retryEvents, err := service.Start(t.Context(), "recover-e2e", attempt.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for range retryEvents {
	}
	_, _, status, err := a.st.ExecutionUsage(id)
	if err != nil || status != "partial" {
		t.Fatalf("retry status %s: %v", status, err)
	}
	if original.calls != 2 || fake.calls != 1 || fake.tools != 0 || len(toolRows(t, a, "recover-e2e")) != 1 || !strings.Contains(fake.input, "Approved public source evidence") || strings.Contains(fake.input, "Check second source") || !strings.Contains(fake.input, `"truncated":true`) {
		t.Fatalf("replayed research or missed evidence: original=%d synthesis=%d tools=%d input=%s", original.calls, fake.calls, fake.tools, fake.input)
	}
}

func TestUnknownRootLocalityRestrictsLaterRecovery(t *testing.T) {
	original := &recoveryResearchModel{}
	a := newADKDelegating(t, original, nil)
	a.SetResolvedModelTier(func(providers.Provider, string) string { return "unknown" })
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "fake_search", out: "approved evidence"}}}
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "unknown-recovery", Goal: "Find the fact", Model: "prov/m1", BoundModelTier: "unknown"}))
	attempt, err := a.st.LatestRecoverableAttempt("unknown-recovery")
	if err != nil || attempt == nil {
		t.Fatalf("unknown root was not restricted for recovery: %+v %v", attempt, err)
	}
	packet, err := a.st.BuildSynthesisPacket(t.Context(), "unknown-recovery", attempt.ID)
	if err != nil || !packet.Attempt.Local {
		t.Fatalf("unknown root packet was not restricted: %+v %v", packet.Attempt, err)
	}
}
