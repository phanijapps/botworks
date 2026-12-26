package sysprompt

import (
	"strings"
	"testing"
)

// TestMCPBody (36): the <mcp> body — the configured MCP servers, one line
// each, under a first line that says how their tools are reached, and a
// last line naming the two verbs (unchanged); none, no body.
func TestMCPBody(t *testing.T) {
	if MCPBody(nil) != "" {
		t.Fatalf("no servers, no body: %q", MCPBody(nil))
	}
	got := MCPBody([]MCPServer{
		{Name: "brave-mcp", Purpose: "Web search and fetch (9 tools: brave_web_search, …)"},
		{Name: "files", Purpose: "2 tools: read, write"},
	})
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %q", lines)
	}
	if lines[1] != "- brave-mcp — Web search and fetch (9 tools: brave_web_search, …)" || lines[2] != "- files — 2 tools: read, write" {
		t.Fatalf("rows = %q", lines[1:3])
	}
	for _, want := range []string{"MCP", "`karta`"} {
		if !strings.Contains(lines[0], want) {
			t.Fatalf("the first line lacks %q: %q", want, lines[0])
		}
	}
	for _, want := range []string{"`karta mcp tools SERVER`", "`karta mcp call SERVER TOOL --json {…}`"} {
		if !strings.Contains(lines[3], want) {
			t.Fatalf("the last line lacks %q: %q", want, lines[3])
		}
	}
	// a server with no purpose known still gets its line
	if !strings.Contains(MCPBody([]MCPServer{{Name: "bare"}}), "- bare — ") {
		t.Fatalf("a bare server: %q", MCPBody([]MCPServer{{Name: "bare"}}))
	}
}
