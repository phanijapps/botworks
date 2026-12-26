package wards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// The pixelforge case, end to end on the real runtime root: a ward seeded with
// the placeholder next to an agent definition; the definition is compiled into
// the file, recompiled when the agent changes, never written over the
// operator's own rules — and a run's prompt gets the operator's rules only.
func TestCompileWardInstructionsWritesTheAgentDefinitionAndNeverAnOperatorsRules(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	root := filepath.Join(base, "vault")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	vault, err := OpenManaged(ctx, root, filepath.Join(base, "home"), os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	ward, err := vault.RegisterWard(ctx, "lora", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	// The runtime dir exists and the file is the setup placeholder, as pixelforge's was.
	if _, err := vault.SaveAgentPrompt("lora", "trainer", domain.WardInstructionsPlaceholder, true); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(ward.Location.Path, ".zbot", wardInstructionsFile)
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	definition := "## Soul\n\nYou train LoRAs.\n\n## Operating instructions\n\n### Goal\n\nTrain image LoRAs locally."

	if written, err := vault.CompileWardInstructions("lora", "trainer", definition); err != nil || !written {
		t.Fatalf("the placeholder is replaced by the compiled definition: written=%v %v", written, err)
	}
	if got := read(); !domain.IsCompiledWardInstructions(got) || !strings.Contains(got, "trainer") || !strings.HasSuffix(got, definition+"\n") {
		t.Fatalf("compiled from the agent, saying so:\n%s", got)
	}
	// The agent changes in ~/.zbot/agents: the previous compile is rewritten; the same definition is not.
	if written, err := vault.CompileWardInstructions("lora", "trainer", definition); err != nil || written {
		t.Fatalf("unchanged: not rewritten: written=%v %v", written, err)
	}
	changed := strings.Replace(definition, "Train image LoRAs locally.", "Train image LoRAs locally and validate fidelity.", 1)
	if written, err := vault.CompileWardInstructions("lora", "trainer", changed); err != nil || !written || !strings.HasSuffix(read(), changed+"\n") {
		t.Fatalf("a changed agent is recompiled over the previous compile: written=%v %v", written, err)
	}
	// What a run's prompt gets: nothing from a compiled file — the agent block carries it.
	if rules, _, err := vault.ReadRunInstructions("lora", ""); err != nil || rules != "" {
		t.Fatalf("a compiled file contributes no ward rules: %q %v", rules, err)
	}
	// Nor from the placeholder.
	if err := os.WriteFile(file, []byte(domain.WardInstructionsPlaceholder), 0o600); err != nil {
		t.Fatal(err)
	}
	if rules, _, err := vault.ReadRunInstructions("lora", ""); err != nil || rules != "" {
		t.Fatalf("the placeholder contributes no ward rules: %q %v", rules, err)
	}
	// The operator writes the ward's rules: they reach the prompt, and are never overwritten.
	own := "# Ward rules\n\nNever delete a checkpoint; archive it under models/archive first."
	if err := os.WriteFile(file, []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	if written, err := vault.CompileWardInstructions("lora", "trainer", changed); err != nil || written {
		t.Fatalf("the operator's rules are never overwritten: written=%v %v", written, err)
	}
	if got := read(); got != own {
		t.Fatalf("intact: %q", got)
	}
	if rules, _, err := vault.ReadRunInstructions("lora", ""); err != nil || rules != own {
		t.Fatalf("the operator's rules are the ward rules: %q %v", rules, err)
	}
	// The editor still reads the compiled file, so the operator can start from it.
	if err := os.WriteFile(file, []byte(domain.CompiledWardInstructions("trainer", changed)), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, err := vault.ReadAgentPrompt("lora", "trainer"); err != nil || !strings.Contains(text, "Train image LoRAs locally and validate fidelity.") {
		t.Fatalf("the editor sees the compiled instructions: %q %v", text, err)
	}
	// Nothing to compile, a ward without a runtime dir: no write, no error.
	if written, err := vault.CompileWardInstructions("lora", "trainer", "  "); err != nil || written {
		t.Fatalf("an empty definition compiles nothing: written=%v %v", written, err)
	}
	if written, err := vault.CompileWardInstructions("no-such-ward", "trainer", changed); err != nil || written {
		t.Fatalf("a ward without a runtime dir: written=%v %v", written, err)
	}
}
