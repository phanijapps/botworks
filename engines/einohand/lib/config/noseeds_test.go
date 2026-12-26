package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestNoAnalystSeeds (38d): a fresh home seeds no analyst — not the
// analyst's rubric (intent-analysis.md), its plan protocol (intent-plan.md),
// its kind (intent_analysis.yaml), its agent (agents/intent-analyst.md); nor
// the eino engine's tools.md and research-protocol.md, which no kind has
// named since 31. A home that already carries them keeps them (seeds never
// delete).
func TestNoAnalystSeeds(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, paths); err != nil {
		t.Fatal(err)
	}
	prompts := paths.ConfigDir("prompts")
	for _, gone := range []string{
		filepath.Join(prompts, "intent-analysis.md"),
		filepath.Join(prompts, "intent-plan.md"),
		filepath.Join(prompts, "tools.md"),
		filepath.Join(prompts, "research-protocol.md"),
		filepath.Join(paths.AgentsDir, "intent-analyst.md"),
		filepath.Join(kindsDir(paths), "intent_analysis.yaml"),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("a retired seed was written: %s", gone)
		}
	}
	for _, kept := range []string{
		filepath.Join(kindsDir(paths), "research.yaml"),
		filepath.Join(kindsDir(paths), "quick_chat.yaml"),
		filepath.Join(prompts, "hand-research.md"),
		filepath.Join(prompts, "compaction.md"),
	} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("a live seed is missing: %s (%v)", kept, err)
		}
	}
	// an older home keeps what it has: nothing is deleted
	old := filepath.Join(prompts, "intent-analysis.md")
	if err := os.WriteFile(old, []byte("# mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, paths); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(old); err != nil || string(raw) != "# mine\n" {
		t.Fatalf("an existing file was touched: %q %v", raw, err)
	}
}
