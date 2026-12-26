package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestKindsLoseTheRetiredInputs (38b): the analyst's two inputs left with
// it — a research kind that still lists `task_analysis: $task_analysis`
// or `ward_step: $ward_step` loses those lines once, comments and mode
// kept; a kind without them is never written.
func TestKindsLoseTheRetiredInputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "research.yaml")
	before := "# A root goal run's system prompt.\n- role!: role.md\n- task_analysis: $task_analysis\n- skills: $skills\n- ward_step: $ward_step\n- mcp: $mcp\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateRetiredInputs(dir); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != "# A root goal run's system prompt.\n- role!: role.md\n- skills: $skills\n- mcp: $mcp\n" {
		t.Fatalf("the retired lines stayed:\n%s", after)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("the mode was not kept: %v", info.Mode())
	}
	// idempotent, and a clean file is never written
	_ = os.WriteFile(filepath.Join(dir, "quick_chat.yaml"), []byte("- role!: role.md\n"), 0o644)
	if err := migrateRetiredInputs(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); string(again) != string(after) {
		t.Fatalf("a second pass changed the file:\n%s", again)
	}
}

// TestAPre36KindLandsOnTheCurrentShape (38b, review round 2): a marked
// home whose research kind still ends with the old four-line tail
// (context, task_analysis, ward_step, skills) and no `mcp` line runs both
// migrations in order — the retired inputs leave, then the MCP section
// joins — and lands on context, skills, mcp.
func TestAPre36KindLandsOnTheCurrentShape(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, paths); err != nil {
		t.Fatal(err)
	}
	kinds := kindsDir(paths)
	current, _ := os.ReadFile(filepath.Join(kinds, "research.yaml"))
	pre36 := strings.Replace(string(current), "- mcp: $mcp\n", "- task_analysis: $task_analysis\n- ward_step: $ward_step\n", 1)
	if err := os.WriteFile(filepath.Join(kinds, "research.yaml"), []byte(pre36), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seedPromptKinds(ctx, paths, SystemPromptConfig{}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(kinds, "research.yaml"))
	if lines := linesOf(string(after)); strings.Join(lines, "|") != strings.Join(linesOf(string(current)), "|") {
		t.Fatalf("a pre-36 kind did not land on the current shape:\n%s", after)
	}
}
