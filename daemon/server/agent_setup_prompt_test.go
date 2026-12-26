package server

import (
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// A ward set up for an authored agent is born carrying the agent's compiled
// definition, marked as a compile (so the daemon may recompile it and never
// appends it to a prompt) — never the placeholder.
func TestWardSetupPromptIsTheCompiledAgentDefinition(t *testing.T) {
	spec := registry.AgentSpec{Name: "photo-faithful-lora-trainer", Type: registry.AgentWard, Ward: "pixelforge",
		OperatingInstructions: &registry.OperatingInstructions{Goal: "Train image LoRAs locally.", Guardrails: "Keep originals untouched.", Workflow: "1. Review. 2. Train."}}
	got := wardSetupPrompt(spec)
	if domain.WardInstructionsPlaceholder == got || !domain.IsCompiledWardInstructions(got) {
		t.Fatalf("a compile, not the placeholder:\n%s", got)
	}
	for _, want := range []string{"photo-faithful-lora-trainer", "### Goal", "Train image LoRAs locally.", "### Guardrails", "### Workflow"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the definition's %q is in the ward's instructions:\n%s", want, got)
		}
	}
	if domain.WardRulesForPrompt(got) != "" {
		t.Fatal("a compiled file contributes no ward rules to a prompt")
	}
}
