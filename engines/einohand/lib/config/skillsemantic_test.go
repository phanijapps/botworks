package config

import (
	"strings"
	"testing"
)

// skills.semantic_model (35b): the model that writes the skill index's
// semantic fields when the cheapest configured one is not the one
// wanted — "provider/model", or absent.
func TestSkillsSemanticModel(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\n")
	cfg, err := Load(paths)
	if err != nil || cfg.Skills.SemanticModel != "" {
		t.Fatalf("absent: %q %v", cfg.Skills.SemanticModel, err)
	}
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\nskills:\n    semantic_model: p/m\n")
	if cfg, err = Load(paths); err != nil || cfg.Skills.SemanticModel != "p/m" {
		t.Fatalf("set: %q %v", cfg.Skills.SemanticModel, err)
	}
	// a model id may carry a slash of its own
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\nskills:\n    semantic_model: openrouter/openai/gpt-4o\n")
	if cfg, err = Load(paths); err != nil || cfg.Skills.SemanticModel != "openrouter/openai/gpt-4o" {
		t.Fatalf("a routed id: %q %v", cfg.Skills.SemanticModel, err)
	}
	for _, bad := range []string{"just-a-name", "p/", "/m"} {
		writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\nskills:\n    semantic_model: "+bad+"\n")
		if _, err = Load(paths); err == nil || !strings.Contains(err.Error(), "skills.semantic_model") {
			t.Fatalf("%q loaded: %v", bad, err)
		}
	}
}
