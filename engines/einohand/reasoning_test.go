package einohand

import (
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
)

func TestAgentReasoningDefaultAndOverride(t *testing.T) {
	p := providers.Provider{Name: "local", BaseURL: "http://localhost:11434/v1"}
	catalog := providers.NewCatalog()
	catalog.Set("local", []providers.Model{{ID: "m", ThinkingKnown: true, ThinkingEfforts: []string{"low", "high"}, ProviderFingerprint: providers.Fingerprint(p)}})
	e := New(Deps{ModelCatalog: catalog})
	agent := &registry.AgentSpec{Name: "worker", Model: "local/m", ReasoningEffort: "high"}
	ctx := e.agentReasoningContext(t.Context(), agent, p, "m")
	if providers.ReasoningEffort(ctx, p, "m") != "high" {
		t.Fatal("agent preference missing")
	}
	ctx = e.agentReasoningContext(providers.WithReasoningEffort(t.Context(), p, "m", "low"), agent, p, "m")
	if providers.ReasoningEffort(ctx, p, "m") != "low" {
		t.Fatal("conversation preference lost")
	}
	ctx = e.agentReasoningContext(providers.WithReasoningEffort(t.Context(), p, "m", "default"), agent, p, "m")
	if providers.ReasoningEffort(ctx, p, "m") != "" {
		t.Fatal("explicit default lost")
	}
	agent.ReasoningEffort = "max"
	ctx = e.agentReasoningContext(t.Context(), agent, p, "m")
	if providers.ReasoningEffort(ctx, p, "m") != "" {
		t.Fatal("unsupported legacy effort sent")
	}
}
