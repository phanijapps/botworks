package config

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestAnalystAndSkillsKnobsAreRetired (38d): `intent_analysis:` and
// `skills.injection` are retired — a home that still carries them loads
// (whatever the old value said), the keys are named for the boot notice,
// and nothing reads them; `skills.semantic_model` (35b) stays live.
func TestAnalystAndSkillsKnobsAreRetired(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\nintent_analysis:\n    enabled: false\n    model: p/m\nskills:\n    injection: inline\n    semantic_model: q/n\n")
	cfg, err := Load(paths)
	if err != nil {
		t.Fatalf("a home with the retired knobs must load: %v", err)
	}
	if got := cfg.RetiredConfigKeys(); !reflect.DeepEqual(got, []string{"intent_analysis", "skills.injection"}) {
		t.Fatalf("retired keys = %q", got)
	}
	if cfg.Skills.SemanticModel != "q/n" {
		t.Fatalf("the live key beside them: %q", cfg.Skills.SemanticModel)
	}
	// the engine keys (30) are named the same way; a clean home names none
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\nengine: eino\n")
	if cfg, err = Load(paths); err != nil || !reflect.DeepEqual(cfg.RetiredConfigKeys(), []string{"engine"}) {
		t.Fatalf("engine keys: %q %v", cfg.RetiredConfigKeys(), err)
	}
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\n")
	if cfg, err = Load(paths); err != nil || len(cfg.RetiredConfigKeys()) != 0 {
		t.Fatalf("a clean home: %q %v", cfg.RetiredConfigKeys(), err)
	}
	// what pre-38d Default() wrote — `enabled: true` — is a retired key too
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\nintent_analysis:\n    enabled: true\nengine_loop: adk\n")
	if cfg, err = Load(paths); err != nil || !reflect.DeepEqual(cfg.RetiredConfigKeys(), []string{"engine_loop", "intent_analysis"}) {
		t.Fatalf("a pre-38d default: %q %v", cfg.RetiredConfigKeys(), err)
	}
	// the default file no longer discovers them
	raw, err := yaml.Marshal(Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"intent_analysis", "injection"} {
		if strings.Contains(string(raw), gone) {
			t.Fatalf("the default file still names %q: %s", gone, raw)
		}
	}
}
