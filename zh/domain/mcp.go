// The MCP server contract: one manifest's spec. It lives in domain
// because the tools shard's MCP executor, the harness's registry and the
// server all speak it, and none may depend on another. (The probe
// contract — Prober, ProbeResult — is a server concern copied by a later
// proposal when the server arrives; only the spec enters now.)

package domain

// MCPSpec is one MCP server manifest's spec.
type MCPSpec struct {
	Command string            `yaml:"command,omitempty"`
	Args    []string          `yaml:"args,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	URL     string            `yaml:"url,omitempty"`
	// Description is the operator's one line on what the server is for —
	// the first prompt's MCP section shows it (36).
	Description string `yaml:"description,omitempty"`
	Disabled    bool   `yaml:"-"`

	Path string `yaml:"-"`
}
