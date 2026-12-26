package domain

import (
	"strings"
	"testing"
)

func TestWardInstructionsFormatAndReplaceability(t *testing.T) {
	compiled := CompiledWardInstructions("trainer", "## Soul\n\nTrain.")
	if !IsCompiledWardInstructions(compiled) || !strings.Contains(compiled, "trainer") || !strings.HasSuffix(compiled, "## Soul\n\nTrain.\n") {
		t.Fatalf("the compiled file names its agent and carries the definition:\n%s", compiled)
	}
	if IsCompiledWardInstructions(WardInstructionsPlaceholder) {
		t.Fatal("the placeholder is not a compile")
	}
	for _, daemonS := range []string{"", "  \n", WardInstructionsPlaceholder, "  " + WardInstructionsPlaceholder + "\n", compiled} {
		if !WardInstructionsReplaceable(daemonS) || WardRulesForPrompt(daemonS) != "" {
			t.Fatalf("%q is the daemon's to write and contributes no ward rules", daemonS)
		}
	}
	own := "# Ward rules\n\nKeep every checkpoint."
	if WardInstructionsReplaceable(own) || WardRulesForPrompt(own) != own {
		t.Fatal("the operator's rules are never replaced and are the ward rules")
	}
	// A compile marker inside the operator's text does not make it theirs-to-lose.
	if WardInstructionsReplaceable("my rules\n\n" + compiled) {
		t.Fatal("only a file that OPENS with the marker is a compile")
	}
}
