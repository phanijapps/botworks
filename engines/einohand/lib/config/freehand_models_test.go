package config

import (
	"strings"
	"testing"
)

// compaction.freehand_models (37): a model → the context policy named for
// it; read today, used when a policy exists.
func TestCompactionFreehandModels(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\n")
	cfg, err := Load(paths)
	if err != nil || cfg.Compaction.FreehandModels != nil {
		t.Fatalf("absent: %v %v", cfg.Compaction.FreehandModels, err)
	}
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\ncompaction:\n    freehand_models:\n        zai/glm-5.3: loose\n        ollama/qwen3:32b: input-guard\n")
	if cfg, err = Load(paths); err != nil || cfg.Compaction.FreehandModels["zai/glm-5.3"] != "loose" || cfg.Compaction.FreehandModels["ollama/qwen3:32b"] != "input-guard" {
		t.Fatalf("set: %v %v", cfg.Compaction.FreehandModels, err)
	}
	for _, bad := range []string{"compaction:\n    freehand_models:\n        glm-5.3: loose\n", "compaction:\n    freehand_models:\n        zai/glm-5.3: \"\"\n", "compaction:\n    freehand_models:\n        zai/glm-5.3: has space\n", "compaction:\n    freehand_models:\n        zai/glm-5.3: |\n            loose\n"} {
		writeConfig(t, paths, "server:\n    address: 127.0.0.1:9999\n"+bad)
		if _, err = Load(paths); err == nil || !strings.Contains(err.Error(), "compaction.freehand_models") {
			t.Fatalf("%q loaded: %v", bad, err)
		}
	}
}
