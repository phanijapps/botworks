package boot

import (
	"context"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// compilingVault records what the recipe asks the product's vault to compile.
type compilingVault struct {
	domain.WardVault
	calls []string
}

func (v *compilingVault) CompileWardInstructions(ward, agent, prompt string) (bool, error) {
	v.calls = append(v.calls, ward+"←"+agent+":"+prompt)
	return true, nil
}

// Each ward compiles from its DEFAULT agent, else its only agent; two agents
// with no default is the operator's call (none); file-backed (WardPrompt)
// agents are not compiled — their instructions ARE the ward file.
func TestWardInstructionOwners(t *testing.T) {
	agent := func(ward string, options ...func(*registry.AgentSpec)) registry.AgentSpec {
		spec := registry.AgentSpec{Name: ward + "-agent-" + strings.Join([]string{}, ""), Type: registry.AgentWard, Ward: ward, OperatingInstructions: &registry.OperatingInstructions{Goal: "g"}}
		for _, o := range options {
			o(&spec)
		}
		return spec
	}
	named := func(n string) func(*registry.AgentSpec) { return func(s *registry.AgentSpec) { s.Name = n } }
	def := func(s *registry.AgentSpec) { s.WardDefault = true }
	fileBacked := func(s *registry.AgentSpec) { s.WardPrompt = true; s.OperatingInstructions = nil }
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{
		"a-default": agent("a", named("a-default"), def), "a-other": agent("a", named("a-other")),
		"b-solo": agent("b", named("b-solo")),
		"c-one":  agent("c", named("c-one")), "c-two": agent("c", named("c-two")),
		"d-legacy": agent("d", named("d-legacy"), fileBacked),
		"e-chat":   {Name: "e-chat", Type: registry.AgentCompanion, Ward: "e", OperatingInstructions: &registry.OperatingInstructions{Goal: "g"}},
	}}
	got := map[string]string{}
	for ward, spec := range wardInstructionOwners(snap) {
		got[ward] = spec.Name
	}
	want := map[string]string{"a": "a-default", "b": "b-solo"}
	if len(got) != len(want) || got["a"] != want["a"] || got["b"] != want["b"] {
		t.Fatalf("owners: %v, want %v", got, want)
	}
	// The recipe compiles each owner's RENDERED definition into its ward.
	v := &compilingVault{}
	compileWardInstructions(context.Background(), v, snap)
	if len(v.calls) != 2 {
		t.Fatalf("one compile per ward with an owner: %v", v.calls)
	}
	for _, c := range v.calls {
		if (!strings.HasPrefix(c, "a←a-default:") && !strings.HasPrefix(c, "b←b-solo:")) || !strings.Contains(c, "## Operating instructions") {
			t.Fatalf("the agent's rendered persona and instructions: %v", v.calls)
		}
	}
	// A cancelled run compiles nothing; a vault that cannot compile is skipped.
	v = &compilingVault{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	compileWardInstructions(ctx, v, snap)
	if len(v.calls) != 0 {
		t.Fatalf("cancelled: %v", v.calls)
	}
}
