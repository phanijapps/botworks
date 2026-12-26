package boot

import (
	"os"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

// A limits file whose header documents the previous order earns one
// line naming the current one; a current header, or no file, earns none.
func TestLegacyLimitsHeaderIsNoted(t *testing.T) {
	old := "# Resolution order for a model's window: this file → the provider's own\n# report (Ollama) → the built-in table → 128000. The input budget is the\n# window minus the reserve.\nmodels:\n  \"qwen3:32b\": {window: 40960, reserve_output: 8192}\n"
	current := "# Resolution order: this file → the provider's report → the snapshot → the residual table → the cross minimum → 128000.\nmodels: {}\n"
	for _, tc := range []struct {
		name, body string
		lines      int
	}{
		{"the donor's header", old, 1},
		{"a current header", current, 0},
		{"no file", "", 0},
	} {
		paths := config.NewPaths(t.TempDir())
		if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if tc.body != "" {
			if err := os.WriteFile(filepath.Join(paths.ProvidersDir, providers.LimitsFileName), []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var logged []string
		noteLegacyLimitsHeader(paths, func(format string, args ...any) { logged = append(logged, format) })
		if len(logged) != tc.lines {
			t.Errorf("%s: logged %d lines, want %d", tc.name, len(logged), tc.lines)
		}
	}
}
