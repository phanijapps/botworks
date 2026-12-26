package sysprompt

import (
	"strings"
	"testing"

	"zbot/shard/engine/config"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// WithToolRoster writes the marker right after the Tools section — the
// position a plane fills with the roster it actually offers (15). Without
// the option the composed prompt carries no marker.
func TestRosterMarkerSitsAfterTools(t *testing.T) {
	snap := registry.Snapshot{Prompts: map[string]registry.Prompt{}}
	for name, raw := range map[string]string{"role": "## Role\n\nbe", "tools": "## Tools\n\ndiscipline", "custom": "## Custom\n\nextra"} {
		snap.Prompts[name] = registry.Prompt{Name: name, Raw: raw}
	}
	cfg := config.SystemPromptConfig{Role: "role", Tools: "tools", Custom: []string{"custom"}}
	out, err := Compose(cfg, snap, WithToolRoster())
	if err != nil {
		t.Fatal(err)
	}
	i, j, k := strings.Index(out, "discipline"), strings.Index(out, domain.ToolRosterMarker), strings.Index(out, "extra")
	if i < 0 || j < 0 || k < 0 || i >= j || j >= k {
		t.Fatalf("the marker is not between Tools and Custom:\n%s", out)
	}
	plain, err := Compose(cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, domain.ToolRosterMarker) {
		t.Fatalf("a marker without the option:\n%s", plain)
	}
}
