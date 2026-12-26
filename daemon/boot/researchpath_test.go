package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/sysprompt"
)

// TestLeanPromptGuidesAndStaysStable (S0): the quick-chat prompt for one
// message keeps the system message the same bytes whatever was recalled,
// puts the recall in the turn, and — while the kind lists the recall input —
// carries the guidance sentence in the system message on every send, with or
// without a recall. A kind without the section carries no sentence and
// delivers no recall.
func TestLeanPromptGuidesAndStaysStable(t *testing.T) {
	kind := func(t *testing.T, body string) *sysprompt.Splitter {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "quick_chat.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		snap := func() registry.Snapshot {
			return registry.Snapshot{Prompts: map[string]registry.Prompt{"role": {Name: "role", Raw: "# Role\n\nI am Karta."}}}
		}
		pinned, err := sysprompt.NewRenderer(dir, snap, nil).PinSplitter(sysprompt.KindQuickChat)
		if err != nil {
			t.Fatal(err)
		}
		return pinned
	}
	withRecall := kind(t, "- role!: role\n- context: $recall\n")
	none, err := leanPrompt(withRecall, nil)
	if err != nil {
		t.Fatal(err)
	}
	some, err := leanPrompt(withRecall, []string{"prefers concise answers"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := leanPrompt(withRecall, []string{"is in Bangalore"})
	if err != nil {
		t.Fatal(err)
	}
	if none.System == "" || some.System != none.System || other.System != none.System {
		t.Fatalf("the system message is the same bytes whatever was recalled:\n%q\n%q\n%q", none.System, some.System, other.System)
	}
	if !strings.HasPrefix(none.System, "<role>\n# Role\n\nI am Karta.\n</role>\n\n") || !strings.HasSuffix(none.System, sysprompt.RecallGuidance) {
		t.Fatalf("the kind first, then the one guidance sentence:\n%q", none.System)
	}
	if strings.Contains(none.System, "<context>") || strings.Contains(some.System, "Bangalore") {
		t.Fatalf("no recall in the system message:\n%s", some.System)
	}
	if none.Turn != "" || !strings.HasPrefix(some.Turn, "<context>\n") || !strings.HasSuffix(some.Turn, "prefers concise answers\n</context>") {
		t.Fatalf("the recall in the turn, alone, or nothing:\n%q\n%q", none.Turn, some.Turn)
	}
	// a kind that does not list the recall: no sentence, no recall, no refusal
	without := kind(t, "- role!: role\n")
	p, err := leanPrompt(without, []string{"prefers concise answers"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Turn != "" || p.System != "<role>\n# Role\n\nI am Karta.\n</role>" {
		t.Fatalf("a kind without the section delivers no recall and carries no sentence: %+v", p)
	}
	// a broken kind fails the prompt, as it failed the exchange before
	broken := kind(t, "- role!: nowhere\n- context: $recall\n")
	if _, err := leanPrompt(broken, nil); err == nil {
		t.Fatal("a broken kind must fail the prompt")
	}
}
