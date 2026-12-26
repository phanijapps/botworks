package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// AgentSpec is a declarative sub-agent definition loaded from
// ~/.zbot/agents. The system prompt is either literal (SystemPrompt) or a
// reference to a prompt template by name (Prompt).
type AgentSpec struct {
	Name         string   `yaml:"name"`
	SystemPrompt string   `yaml:"system_prompt"`
	Prompt       string   `yaml:"prompt"`
	Model        string   `yaml:"model,omitempty"`
	Tools        []string `yaml:"tools,omitempty"`
	// Description is the when-to-delegate hint surfaced in the delegate
	// tool's description; an agent without one is not offered for
	// delegation (it stays usable via goal requests).
	Description string `yaml:"description,omitempty"`
	// DisplayName is an optional UI label.
	DisplayName string `yaml:"display_name,omitempty"`
	// MaxDepth grants delegation: the agent MAY spawn children while its
	// depth stays below MaxDepth (0 = may not delegate). A config hard cap
	// bounds the tree regardless.
	MaxDepth int `yaml:"max_depth,omitempty"`
	// RequireToolUse nudges a run under this agent once when its FIRST
	// answer carries no tool calls (the guard against narrated tool use —
	// delegation-truthfulness). Off unless declared.
	RequireToolUse bool `yaml:"require_tool_use,omitempty"`
	// RequiredToolGroups lists exact tool names for each required capability.
	// At least one permitted tool in every group must succeed.
	RequiredToolGroups [][]string `yaml:"required_tool_groups,omitempty"`
	// MaxOutputTokens is an opt-in cap for providers that support max_tokens.
	MaxOutputTokens int `yaml:"max_output_tokens,omitempty"`
	// ReasoningEffort is the thinking budget the engine passes to the
	// model for this agent's runs (engine-adk-spine, decision D5): low,
	// medium, high or none — the OpenAI-compatible `reasoning_effort`
	// field, which Ollama ≥ 0.31 translates (`none` → thinking off). Empty
	// = the provider's default. Mechanical agents (builders, the
	// summarizer) declare low/none; judgement agents leave it unset.
	ReasoningEffort string `yaml:"reasoning_effort,omitempty"`

	Path string `yaml:"-"`
}

// Reasoning effort levels an agent may declare.
const (
	EffortLow    = "low"
	EffortMedium = "medium"
	EffortHigh   = "high"
	EffortNone   = "none"
)

func validEffort(v string) bool {
	switch v {
	case "", EffortLow, EffortMedium, EffortHigh, EffortNone:
		return true
	}
	return false
}

// loadAgents loads ~/.zbot/agents/*.yaml plus *.md files whose YAML
// frontmatter carries the spec (the markdown body becomes the system
// prompt). The first spec (lexicographic file order) wins a duplicate-name
// conflict; the conflict is reported with both paths.
func loadAgents(snap *Snapshot, dir string, errs *[]LoadError) {
	for _, e := range readKindDir(dir, KindAgent, errs) {
		if e.IsDir() || skipEntry(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var spec AgentSpec
		switch {
		case isYAML(e.Name()):
			raw, err := os.ReadFile(path)
			if err != nil {
				addErr(errs, path, KindAgent, err)
				continue
			}
			dec := yaml.NewDecoder(strings.NewReader(string(raw)))
			dec.KnownFields(true)
			if err := dec.Decode(&spec); err != nil {
				addErr(errs, path, KindAgent, fmt.Errorf("decode: %w", err))
				continue
			}
		case filepath.Ext(e.Name()) == ".md":
			raw, err := os.ReadFile(path)
			if err != nil {
				addErr(errs, path, KindAgent, err)
				continue
			}
			fm, body, ok := splitFrontmatter(string(raw))
			if !ok {
				addErr(errs, path, KindAgent, fmt.Errorf("no YAML frontmatter"))
				continue
			}
			if err := decodeFrontmatter(fm, &spec); err != nil {
				addErr(errs, path, KindAgent, fmt.Errorf("frontmatter decode: %w", err))
				continue
			}
			if spec.SystemPrompt == "" {
				spec.SystemPrompt = strings.TrimSpace(body)
			}
		default:
			continue
		}
		if spec.Name == "" {
			addErr(errs, path, KindAgent, fmt.Errorf("agent name is required"))
			continue
		}
		if !validEffort(spec.ReasoningEffort) {
			addErr(errs, path, KindAgent, fmt.Errorf("reasoning_effort must be one of %s, %s, %s, %s (got %q)", EffortLow, EffortMedium, EffortHigh, EffortNone, spec.ReasoningEffort))
			continue
		}
		validGroups := true
		for _, group := range spec.RequiredToolGroups {
			if len(group) == 0 {
				validGroups = false
			}
			for _, name := range group {
				if strings.TrimSpace(name) == "" {
					validGroups = false
				}
			}
		}
		if !validGroups {
			addErr(errs, path, KindAgent, fmt.Errorf("required_tool_groups must contain nonempty groups of tool names"))
			continue
		}
		if spec.MaxOutputTokens < 0 || spec.MaxOutputTokens > 131072 {
			addErr(errs, path, KindAgent, fmt.Errorf("max_output_tokens must be between 0 and 131072"))
			continue
		}
		spec.Path = path
		if existing, dup := snap.Agents[spec.Name]; dup {
			addErr(errs, path, KindAgent, fmt.Errorf("duplicate agent name %q (keeping %s)", spec.Name, existing.Path))
			continue
		}
		snap.Agents[spec.Name] = spec
	}
}
