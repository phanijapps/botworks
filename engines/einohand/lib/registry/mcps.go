package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"zbot/zh/domain"

	"gopkg.in/yaml.v3"
)

// MCPSpec is one MCP server manifest's spec. The type lives in zh/domain
// (the probe contract names it, and the harness's registry, server and the
// mcp-bridge shard all speak it); aliased here so the registry's callers
// keep the name.
type MCPSpec = domain.MCPSpec

// mcpFileSpec is the on-disk shape: `enabled` is tri-state on disk
// (absent = enabled) and normalized into MCPSpec.Disabled on load.
type mcpFileSpec struct {
	Command string            `yaml:"command,omitempty"`
	Args    []string          `yaml:"args,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	URL     string            `yaml:"url,omitempty"`
	// Description is the operator's one line on what the server is for
	// (36); the daemon's rewrites keep it.
	Description string `yaml:"description,omitempty"`
	Enabled     *bool  `yaml:"enabled,omitempty"`
}

// loadMCPs loads config/mcps/*.yaml manifests keyed by file stem.
func loadMCPs(snap *Snapshot, dir string, errs *[]LoadError) {
	for _, e := range readKindDir(dir, KindMCP, errs) {
		if e.IsDir() || skipEntry(e.Name()) || !isYAML(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			addErr(errs, path, KindMCP, err)
			continue
		}
		var file mcpFileSpec
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		if err := dec.Decode(&file); err != nil {
			addErr(errs, path, KindMCP, fmt.Errorf("decode: %w", err))
			continue
		}
		spec := MCPSpec{
			Command: file.Command, Args: file.Args, Env: file.Env, URL: file.URL,
			Description: file.Description, Disabled: file.Enabled != nil && !*file.Enabled,
		}
		// At-least-one transport: stdio (command) and/or streamable http
		// (url); declaring neither is the only invalid combination.
		if spec.Command == "" && spec.URL == "" {
			addErr(errs, path, KindMCP, fmt.Errorf("at least one of command (stdio) or url (streamable http) is required; both is valid"))
			continue
		}
		if len(snap.MCPs) >= mcpCapacity {
			addErr(errs, path, KindMCP, fmt.Errorf("mcp capacity %d exceeded; file overflows the managed list (sorted order decides the losers)", mcpCapacity))
			continue
		}
		spec.Path = path
		key := stem(e.Name())
		if existing, dup := snap.MCPs[key]; dup {
			addErr(errs, path, KindMCP, fmt.Errorf("duplicate mcp %q (keeping %s)", key, existing.Path))
			continue
		}
		snap.MCPs[key] = spec
	}
}
