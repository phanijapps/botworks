package config

// The in-run context budget knobs (engine-adk-spine slice 1): how skills
// reach a model, which model writes in-run summaries, and how much one
// tool result may contribute to the context. Each default is an operator
// decision (D3 skills on demand, D4 a cheap summarizer, Q2b a byte cap).

import (
	"fmt"
	"strings"
	"unicode"
)

// SkillsConfig is the skill-index settings: `semantic_model` (35b) overrides the model that writes the
// skill index's semantic fields — "provider/model", or absent, the
// cheapest configured model (a local one is free, else the lowest
// published input price); `injection` (the old progressive/bodies switch)
// is retired (38d) — parsed, never read.
type SkillsConfig struct {
	Injection     string `yaml:"injection,omitempty"` // retired (38d): parsed for the boot notice, never read
	SemanticModel string `yaml:"semantic_model"`
}

// DefaultToolResultCap is the in-run cap on one tool result (bytes). The
// solar run's five shell dumps were 25–38 KB each and rode every later
// step (≈350k tokens); 12 KB keeps a usable head and offloads the rest.
// Delegation previews honor smaller configured caps but never exceed
// this maximum. Loaded skills remain exempt from result reduction.
const DefaultToolResultCap = 12 * 1024

// applyContextBudgetDefaults fills absent keys and rejects unknown or
// malformed values (strict decode): skills.semantic_model
// and compaction.summarizer (each a qualified provider/model-id),
// compaction.freehand_models (a qualified model → a one-word policy
// name), compaction.tool_result_cap. The summarizer has no default — empty IS the
// run's own model; the semantic model empty IS the cheapest configured one.
// `skills.injection` is retired (38d): parsed, never read, never validated.
func applyContextBudgetDefaults(cfg *Config, file string) error {
	if ref := cfg.Compaction.Summarizer; ref != "" {
		if p, m, ok := strings.Cut(ref, "/"); !ok || p == "" || m == "" || strings.Contains(m, "/") {
			return fmt.Errorf("config: %s: compaction.summarizer must be a qualified provider/model-id (got %q)", file, ref)
		}
	}
	// the model id may itself carry a slash (openrouter/openai/gpt-4o)
	for model, policy := range cfg.Compaction.FreehandModels {
		if p, m, ok := strings.Cut(model, "/"); !ok || p == "" || m == "" {
			return fmt.Errorf("config: %s: compaction.freehand_models keys are qualified provider/model-ids (got %q)", file, model)
		}
		if policy == "" || strings.IndexFunc(policy, unicode.IsSpace) >= 0 {
			return fmt.Errorf("config: %s: compaction.freehand_models[%s] names a policy (got %q)", file, model, policy)
		}
	}
	if ref := cfg.Skills.SemanticModel; ref != "" {
		if p, m, ok := strings.Cut(ref, "/"); !ok || p == "" || m == "" {
			return fmt.Errorf("config: %s: skills.semantic_model must be a qualified provider/model-id (got %q)", file, ref)
		}
	}
	switch {
	case cfg.Compaction.ToolResultCap == 0:
		cfg.Compaction.ToolResultCap = DefaultToolResultCap
	case cfg.Compaction.ToolResultCap < 0:
		return fmt.Errorf("config: %s: compaction.tool_result_cap must be a positive number of bytes", file)
	}
	return nil
}
