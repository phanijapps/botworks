package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
)

type stubTool struct{ def domain.Def }

func (s stubTool) Name() string                               { return s.def.Name }
func (s stubTool) Def() domain.Def                            { return s.def }
func (s stubTool) Exec(context.Context, string) domain.Result { return domain.Result{} }

func TestMCPDiscoveryAndCallResolution(t *testing.T) {
	inv := []domain.Tool{
		stubTool{domain.Def{Name: "shell", Description: "run shell"}},
		stubTool{domain.Def{Name: "mcp_github_list_prs", Description: "List pull requests. More text.", ParamsJSON: `{"type":"object","properties":{"repo":{"type":"string"}}}`}},
		stubTool{domain.Def{Name: "mcp_web_fetch", Description: "Fetch a URL."}},
	}
	if got := ListText(inv); !strings.Contains(got, "github (1 tools)") || !strings.Contains(got, "web (1 tools)") {
		t.Fatalf("ListText: %s", got)
	}
	if got := ToolsText(inv, "github"); !strings.Contains(got, "karta mcp call github list_prs") {
		t.Fatalf("ToolsText: %s", got)
	}
	desc, err := DescribeText(inv, "github", "list_prs")
	if err != nil || !strings.Contains(desc, `"repo"`) {
		t.Fatalf("DescribeText: %q %v", desc, err)
	}
	if _, err := DescribeText(inv, "github", "missing"); !errors.Is(err, ErrNotOffered) {
		t.Fatalf("want ErrNotOffered, got %v", err)
	}
	errInv := errors.New("invalid")
	inner, raw, err := ResolveCall(inv, []string{"github", "list_prs"}, `{"repo":"x"}`, errInv)
	if err != nil || inner != "mcp_github_list_prs" || string(raw) != `{"repo":"x"}` {
		t.Fatalf("ResolveCall: %q %q %v", inner, raw, err)
	}
	filtered := FilterByServers(inv, []string{"github"})
	if len(filtered) != 2 || Servers(filtered)[0] != "github" {
		t.Fatalf("FilterByServers kept %d tools: %v", len(filtered), Servers(filtered))
	}
	none := FilterByServers(inv, []string{})
	if len(none) != 1 || len(Servers(none)) != 0 {
		t.Fatalf("FilterByServers([]) must drop all MCP tools, got %d tools: %v", len(none), Servers(none))
	}
	all := FilterByServers(inv, nil)
	if len(all) != 3 {
		t.Fatalf("FilterByServers(nil) must keep all tools, got %d", len(all))
	}
}
