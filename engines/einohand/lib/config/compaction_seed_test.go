package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestCompactionPromptSeedsOnceAndHonoursDeletion: a fresh home receives
// compaction.md once; an edited file is never overwritten; a deleted file
// is never resurrected once the marker has dropped.
func TestCompactionPromptSeedsOnceAndHonoursDeletion(t *testing.T) {
	home := t.TempDir()
	paths := NewPaths(home)
	for _, d := range []string{paths.ConfigDir("prompts"), paths.AgentsDir} {
		if d != "" {
			_ = os.MkdirAll(d, 0o755)
		}
	}
	ctx := context.Background()
	if err := seedCompactionPrompt(ctx, paths); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(paths.ConfigDir("prompts"), CompactionPromptName)
	raw, err := os.ReadFile(dst)
	if err != nil || string(raw) == "" || !contains(string(raw), "## Critical Context") {
		t.Fatalf("seed missing or wrong format: %v %q", err, raw)
	}
	// The marker's PRESENCE means "already seeded": later boots skip the
	// seed entirely, so an edit is never overwritten and a deletion never
	// resurrected.
	if !markerExists(home, compactionSeedMarker) {
		t.Fatal("seed marker not written; later boots would re-seed")
	}
	// Operator edits: untouched on the next boot.
	if err := os.WriteFile(dst, []byte("## My own format"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = seedCompactionPrompt(ctx, paths)
	if raw, _ = os.ReadFile(dst); string(raw) != "## My own format" {
		t.Fatal("operator edit overwritten")
	}
	// Operator deletes: stays deleted, because the marker gates the whole
	// seed (create-if-absent alone would resurrect it).
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	_ = seedCompactionPrompt(ctx, paths)
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("deleted prompt resurrected")
	}
}

func contains(hay, needle string) bool {
	return len(hay) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(hay); i++ {
			if hay[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
