package boot

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRetiredKeysNotice (38d): a home that still names a retired key hears
// it once, naming every key present; a clean home hears nothing.
func TestRetiredKeysNotice(t *testing.T) {
	var lines []string
	logf := func(format string, args ...any) {
		lines = append(lines, strings.TrimSpace(fmt.Sprintf(format, args...)))
	}
	retiredKeysNotice(nil, logf)
	if len(lines) != 0 {
		t.Fatalf("a clean home heard: %q", lines)
	}
	retiredKeysNotice([]string{"engine", "intent_analysis", "skills.injection"}, logf)
	if len(lines) != 1 || !strings.Contains(lines[0], "engine, intent_analysis, skills.injection: retired — remove them") {
		t.Fatalf("the notice: %q", lines)
	}
	retiredKeysNotice([]string{"skills.injection"}, logf)
	if len(lines) != 2 || !strings.HasSuffix(lines[1], "remove it") {
		t.Fatalf("one key: %q", lines[1])
	}
	// the analyst's agent file, when a home still has it (38d)
	agents := t.TempDir()
	logf2 := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	retiredAnalystSeedNotice(agents, logf2)
	if err := os.WriteFile(filepath.Join(agents, "intent-analyst.md"), []byte("---\nname: intent-analyst\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	retiredAnalystSeedNotice(agents, logf2)
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, "intent-analyst.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	retiredAnalystSeedNotice(other, logf2)
	if len(lines) != 3 || !strings.Contains(lines[2], "agents/intent-analyst.md is the retired pre-run analyst's seed") {
		t.Fatalf("the analyst-file notice: %q", lines)
	}
}
