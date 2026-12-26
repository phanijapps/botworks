package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMCPDescriptionLoadsAndSurvivesAWrite (36): an operator's one line on
// what a server is for — `description:` in the manifest — loads with the
// spec and stays through the daemon's own rewrites (an update renders the
// manifest from the spec).
func TestMCPDescriptionLoadsAndSurvivesAWrite(t *testing.T) {
	d := tempDirs(t)
	if err := os.MkdirAll(d.MCPs, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "command: npx\nargs: [\"-y\", \"server\"]\ndescription: Web search through Brave\n"
	if err := os.WriteFile(filepath.Join(d.MCPs, "brave-mcp.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	r := New()
	if _, errs := r.LoadAll(d); len(errs) > 0 {
		t.Fatal(errs)
	}
	spec, ok := r.Snapshot().MCPs["brave-mcp"]
	if !ok || spec.Description != "Web search through Brave" {
		t.Fatalf("description not loaded: %+v", spec)
	}
	// the daemon's own rewrite keeps it
	spec.Disabled = true
	if _, err := r.UpdateMCP("brave-mcp", "", spec); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(d.MCPs, "brave-mcp.yaml"))
	if err != nil || !strings.Contains(string(raw), "description: Web search through Brave") {
		t.Fatalf("the rewrite dropped the description: %v %s", err, raw)
	}
	if again := r.Snapshot().MCPs["brave-mcp"]; again.Description != spec.Description || !again.Disabled {
		t.Fatalf("after the rewrite: %+v", again)
	}
	// a server without one writes no empty key
	if _, err := r.CreateMCP("plain", MCPSpec{Command: "run"}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(filepath.Join(d.MCPs, "plain.yaml"))
	if strings.Contains(string(raw), "description") {
		t.Fatalf("an empty description was written: %s", raw)
	}
}
