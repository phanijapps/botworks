package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"
)

// TestMcpUpdateKeepsTheDescription (36, reviewer round 1): the contract
// has no `description` field, so an update's body cannot carry one — a
// toggle, an edit or a rename through the API must keep the line the
// operator wrote in the manifest, or the first prompt's purpose silently
// degrades to the tool summary.
func TestMcpUpdateKeepsTheDescription(t *testing.T) {
	srv := newTestServer(nil, providers.NewCatalog())
	daemon := httptest.NewServer(srv.Routes())
	defer daemon.Close()

	if code, body := mustDo(t, daemon, "POST", "/api/mcps", map[string]any{"name": "brave", "stdio": map[string]any{"command": "brave-mcp"}}); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	// the operator edits the manifest by hand
	spec, _ := srv.reg.Snapshot().MCPs["brave"]
	spec.Description = "Web search through Brave"
	if _, err := srv.reg.UpdateMCP("brave", "", spec); err != nil {
		t.Fatal(err)
	}
	manifest := spec.Path
	hasLine := func(step string) {
		t.Helper()
		raw, err := os.ReadFile(manifest)
		if err != nil || !strings.Contains(string(raw), "description: Web search through Brave") {
			t.Fatalf("%s: the manifest lost its description: %v %s", step, err, raw)
		}
	}
	hasLine("after the edit")

	// a toggle (enabled: false) and an edit (a new arg) through the API
	for _, step := range []struct {
		name string
		body map[string]any
	}{
		{"toggle", map[string]any{"enabled": false, "stdio": map[string]any{"command": "brave-mcp"}}}, // the Settings toggle sends the transports too
		{"edit", map[string]any{"stdio": map[string]any{"command": "brave-mcp", "args": []string{"--verbose"}}}},
	} {
		if code, body := mustDo(t, daemon, "PATCH", "/api/mcps/brave", step.body); code != http.StatusOK {
			t.Fatalf("%s: %d %s", step.name, code, body)
		}
		hasLine("after the " + step.name)
	}
	if cur := srv.reg.Snapshot().MCPs["brave"]; cur.Description != "Web search through Brave" {
		t.Fatalf("the spec lost its description: %+v", cur)
	}
	// a rename keeps it too
	if code, body := mustDo(t, daemon, "PATCH", "/api/mcps/brave", map[string]any{"name": "brave2", "stdio": map[string]any{"command": "brave-mcp"}}); code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, body)
	}
	renamed := srv.reg.Snapshot().MCPs["brave2"]
	if renamed.Description != "Web search through Brave" {
		t.Fatalf("the rename lost the description: %+v", renamed)
	}
	manifest = renamed.Path
	hasLine("after the rename")
	// an edit-as-JSON replace: the mapper does not know the key (it warns
	// "ignored unknown key"), so the manifest's current line is kept
	if code, body := mustDo(t, daemon, "POST", "/api/mcps/import", map[string]any{
		// the pasted entry carries a description of its own: the mapper drops
		// the key, and the manifest's current line is what stays
		"document":    "{\"mcpServers\":{\"brave2\":{\"command\":\"brave-mcp\",\"args\":[\"--quiet\"],\"description\":\"pasted\"}}}",
		"replaceName": "brave2",
	}); code != http.StatusOK {
		t.Fatalf("import replace: %d %s", code, body)
	}
	hasLine("after the edit-as-JSON replace")
}
