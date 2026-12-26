package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestKindsGainTheMCPSection (36): a home whose research.yaml carries the
// shipped dynamic tail — context, skills, last (since 38b dropped the
// analyst's two inputs) — and no `mcp` line gains `- mcp: $mcp` once, at the end; the file's
// comments and mode are kept. A file that already names the key, one
// whose tail the owner changed, and the quick-chat kind are never
// written.
func TestKindsGainTheMCPSection(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, paths); err != nil {
		t.Fatal(err)
	}
	kinds := kindsDir(paths)
	current, err := os.ReadFile(filepath.Join(kinds, "research.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(current), "- skills: $skills\n- mcp: $mcp\n") {
		t.Fatalf("the shipped research kind does not end with the skills and mcp lines:\n%s", current)
	}
	previous := strings.Replace(string(current), "- mcp: $mcp\n", "", 1)
	ownerTail := strings.Replace(previous, "- skills: $skills\n", "- skills: $skills\n- alpha: alpha.md\n", 1) // a static section after the tail: owner-shaped
	withKey := "- mcp: $mcp\n" + previous                                                                      // the owner put it first; a second line must not join it
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(kinds, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	home := write("research.yaml", previous, 0o600)
	_ = write("quick_chat.yaml", previous, 0o600) // the same tail in another kind is not the research kind

	// a marked home: nothing is seeded, the section is only carried
	if err := seedPromptKinds(ctx, paths, SystemPromptConfig{}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(home)
	if lines := linesOf(string(after)); strings.Join(lines, "|") != strings.Join(linesOf(string(current)), "|") {
		t.Fatalf("the previous default did not gain the line:\n%s", after)
	}
	if info, _ := os.Stat(home); info.Mode().Perm() != 0o600 {
		t.Fatalf("the mode was not kept: %v", info.Mode())
	}
	if q, _ := os.ReadFile(filepath.Join(kinds, "quick_chat.yaml")); string(q) != previous {
		t.Fatalf("the quick-chat kind was written:\n%s", q)
	}

	// an owner's file whose tail differs, or that names the key already: never written
	dir := t.TempDir()
	kept := filepath.Join(dir, "research.yaml")
	for name, body := range map[string]string{"owner": ownerTail, "with-key": withKey} {
		if err := os.WriteFile(kept, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := migrateMCPSection(dir); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(kept); string(got) != body {
			t.Fatalf("%s: written:\n%s", name, got)
		}
	}
	// and idempotent: a second pass over the carried file changes nothing
	if out, changed := mcpSectionLines(string(after)); changed {
		t.Fatalf("a carried file was changed again:\n%s", out)
	}
}
