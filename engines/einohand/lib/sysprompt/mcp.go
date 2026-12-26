package sysprompt

import "strings"

// MCP servers in the first prompt (36). The verbs were there — `karta mcp
// tools SERVER`, `karta mcp call SERVER TOOL` — and nothing told the model
// which servers exist: it guessed. The research kind's `mcp: $mcp` section
// lists them, one line each; the verbs are unchanged.

// MCPServer is one line: the server's name and what it is for — the
// operator's `description:` from its manifest, else a summary of the tools
// the live roster offers under it (the composition root decides).
type MCPServer struct {
	Name    string
	Purpose string
}

// MCPBody is the <mcp> body: a first line saying how the tools are
// reached, one line per server, a last line naming the two verbs. No
// servers, no body (the section is skipped).
func MCPBody(servers []MCPServer) string {
	if len(servers) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("MCP servers this home configured; the tools a run may use are reached through the one command, `karta`:\n")
	for _, s := range servers {
		purpose := s.Purpose
		if purpose == "" {
			purpose = "no tools listed for this run"
		}
		b.WriteString("- " + s.Name + " — " + purpose + "\n")
	}
	b.WriteString("`karta mcp tools SERVER` lists the tools a run may use; `karta mcp call SERVER TOOL --json {…}` calls one.\n")
	return b.String()
}
