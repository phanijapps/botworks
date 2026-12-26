package boot

import (
	"context"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

type namedTools []domain.Tool

func (n namedTools) Tools() []domain.Tool { return n }

// TestMCPServerLines (36): the first prompt's MCP lines are the configured,
// enabled servers — the operator's description when the manifest has one,
// else a summary of the tools the live roster offers under the server.
func TestMCPServerLines(t *testing.T) {
	snap := registry.Snapshot{MCPs: map[string]registry.MCPSpec{
		"brave-mcp": {Command: "npx", Description: "Web search through Brave"},
		"files":     {URL: "http://127.0.0.1:1/mcp"},
		"off":       {Command: "x", Disabled: true},
	}}
	caps := domain.NewCapabilityRegistry()
	caps.Publish(domain.Capability{Name: "mcp", Provider: namedTools{
		fakeTyped("mcp_brave-mcp_web_search"), fakeTyped("mcp_files_read"), fakeTyped("mcp_files_write"), fakeTyped("mcp_files_stat"),
	}})
	got := mcpServerLines(snap, caps)
	if len(got) != 2 || got[0].Name != "brave-mcp" || got[1].Name != "files" {
		t.Fatalf("lines = %+v", got)
	}
	if got[0].Purpose != "Web search through Brave" {
		t.Fatalf("the description is the purpose: %+v", got[0])
	}
	if got[1].Purpose != "3 tools: read, stat, write" {
		t.Fatalf("a server without a description is summarised from its tools: %+v", got[1])
	}
	// a multi-line description is one line in the prompt (reviewer round 1)
	snap.MCPs["brave-mcp"] = registry.MCPSpec{Command: "npx", Description: "Web search\n  through Brave"}
	if got := mcpServerLines(snap, caps); got[0].Purpose != "Web search through Brave" {
		t.Fatalf("a folded description: %q", got[0].Purpose)
	}
	snap.MCPs["brave-mcp"] = registry.MCPSpec{Command: "npx", Description: "Web search through Brave"}
	// no roster: a server without a description says only that
	if got := mcpServerLines(snap, nil); len(got) != 2 || got[1].Purpose != "no tools listed for this run" {
		t.Fatalf("without a roster: %+v", got)
	}
	// nothing configured, nothing
	if got := mcpServerLines(registry.Snapshot{}, caps); got != nil {
		t.Fatalf("no servers: %+v", got)
	}
}

func fakeTyped(name string) domain.Tool { return typedDef{name: name} }

type typedDef struct{ name string }

func (t typedDef) Def() domain.Def { return domain.Def{Name: t.name, Description: "does " + t.name} }
func (t typedDef) Exec(_ context.Context, _ string) domain.Result {
	return domain.Result{}
}
