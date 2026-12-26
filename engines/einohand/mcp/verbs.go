// Package mcp implements einohand's `karta mcp` discovery and call resolution
// over the run's live capability inventory.
package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"zbot/zh/domain"
)

// ErrNotOffered marks a requested MCP tool or server that is absent from the
// run's live inventory.
var ErrNotOffered = errors.New("not offered")

// Servers returns the sorted MCP server names present in inv.
func Servers(inv []domain.Tool) []string {
	seen := map[string]bool{}
	for _, t := range inv {
		if rest, ok := strings.CutPrefix(t.Def().Name, "mcp_"); ok {
			if i := strings.IndexByte(rest, '_'); i > 0 {
				seen[rest[:i]] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// ToolNames returns the sorted tool names (without the `mcp_<server>_` prefix)
// offered by server in inv.
func ToolNames(inv []domain.Tool, server string) []string {
	prefix := "mcp_" + server + "_"
	var out []string
	for _, t := range inv {
		if name, ok := strings.CutPrefix(t.Def().Name, prefix); ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// ListText formats `karta mcp list`: every MCP server offered to this run with
// its tool count and next discovery command.
func ListText(inv []domain.Tool) string {
	servers := Servers(inv)
	if len(servers) == 0 {
		return "No MCP servers are offered to this run."
	}
	lines := make([]string, 0, len(servers)+1)
	lines = append(lines, "MCP servers offered to this run:")
	for _, s := range servers {
		tools := ToolNames(inv, s)
		lines = append(lines, fmt.Sprintf("  %s (%d tools) — `karta mcp tools %s`", s, len(tools), s))
	}
	return strings.Join(lines, "\n")
}

// ToolsText formats `karta mcp tools SERVER`.
func ToolsText(inv []domain.Tool, server string) string {
	prefix := "mcp_" + server + "_"
	var lines []string
	for _, t := range inv {
		name := t.Def().Name
		if strings.HasPrefix(name, prefix) {
			lines = append(lines, "karta mcp call "+server+" "+strings.TrimPrefix(name, prefix)+" — "+summary(t.Def().Description))
		}
	}
	sort.Strings(lines)
	head := []string{"Tools the " + server + " MCP server offers this run:"}
	if len(lines) == 0 {
		head = append(head, "  (none — the server is not configured, or not offered to this run)")
	}
	return strings.Join(append(head, lines...), "\n")
}

// DescribeText formats `karta mcp describe SERVER TOOL` without executing the tool.
func DescribeText(inv []domain.Tool, server, toolName string) (string, error) {
	inner := "mcp_" + server + "_" + toolName
	for _, t := range inv {
		if t.Def().Name == inner {
			def := t.Def()
			schema := strings.TrimSpace(def.ParamsJSON)
			if schema == "" {
				schema = "{}"
			}
			var b strings.Builder
			fmt.Fprintf(&b, "karta mcp call %s %s --json {…}\n", server, toolName)
			if desc := strings.TrimSpace(def.Description); desc != "" {
				fmt.Fprintf(&b, "%s\n", desc)
			}
			fmt.Fprintf(&b, "Parameters schema:\n%s", schema)
			return b.String(), nil
		}
	}
	return "", fmt.Errorf("%w: `%s` is not offered to this run; run `karta mcp tools %s`", ErrNotOffered, inner, server)
}

// ResolveCall validates and resolves `karta mcp call SERVER TOOL --json {…}`
// against inv, returning the inner tool name and raw JSON payload.
func ResolveCall(inv []domain.Tool, args []string, rawJSON string, errInvalid error) (string, json.RawMessage, error) {
	if len(args) != 2 {
		return "", nil, fmt.Errorf("%w: `karta mcp call SERVER TOOL` takes exactly the server and the tool", errInvalid)
	}
	inner := "mcp_" + args[0] + "_" + args[1]
	if !offered(inv, inner) {
		return "", nil, fmt.Errorf("%w: `%s` is not offered to this run; run `karta help` or `karta mcp tools %s`", ErrNotOffered, inner, args[0])
	}
	payload := json.RawMessage(rawJSON)
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	return inner, payload, nil
}

// FilterByServers keeps non-MCP tools untouched and filters `mcp_<server>_*`
// tools to only servers named in allow. Nil allow keeps all MCP tools; a
// non-nil empty slice (`mcps: []`) drops all MCP tools (symmetric with `tools: []`).
func FilterByServers(inv []domain.Tool, allow []string) []domain.Tool {
	if allow == nil {
		return inv
	}
	okServer := make(map[string]bool, len(allow))
	for _, s := range allow {
		okServer[s] = true
	}
	out := make([]domain.Tool, 0, len(inv))
	for _, t := range inv {
		rest, isMCP := strings.CutPrefix(t.Def().Name, "mcp_")
		if !isMCP {
			out = append(out, t)
			continue
		}
		if i := strings.IndexByte(rest, '_'); i > 0 && okServer[rest[:i]] {
			out = append(out, t)
		}
	}
	return out
}

func offered(inv []domain.Tool, inner string) bool {
	for _, t := range inv {
		if t.Def().Name == inner {
			return true
		}
	}
	return false
}

func summary(desc string) string {
	s := strings.Join(strings.Fields(desc), " ")
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	if runes := []rune(s); len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return s
}
