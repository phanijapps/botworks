package boot

import (
	"fmt"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/config"
)

type bootPolicy struct{ name string }

func (b bootPolicy) Check(compaction.Request) error { return nil }

// TestContextPoliciesAtBoot (37): the composition root maps the models
// `compaction.freehand_models` names to the policies that exist; a name
// that is no policy yet is said once and the default policy applies.
func TestContextPoliciesAtBoot(t *testing.T) {
	known := compaction.KnownPolicies()
	known["loose"] = bootPolicy{"loose"}
	var notes []string
	logf := func(format string, args ...any) { notes = append(notes, fmt.Sprintf(format, args...)) }
	for_ := contextPoliciesFor(config.CompactionConfig{FreehandModels: map[string]string{"zai/glm-5.3": "loose", "zai/m2": "tight"}}, known, logf)
	if for_("zai", "glm-5.3") != compaction.ContextPolicy(bootPolicy{"loose"}) {
		t.Fatalf("a configured model did not get its policy: %T", for_("zai", "glm-5.3"))
	}
	if _, ok := for_("zai", "m2").(compaction.One); !ok { // the default since 39: the guard and the clearing
		t.Fatalf("an unknown policy name did not fall back to the default: %T", for_("zai", "m2"))
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "compaction.freehand_models") || !strings.Contains(notes[0], "zai/m2") || !strings.Contains(notes[0], "tight") {
		t.Fatalf("notes = %q", notes)
	}
	// no config: the default policy (the guard and the clearing, 39), nothing said
	notes = nil
	for_ = contextPoliciesFor(config.CompactionConfig{}, compaction.KnownPolicies(), logf)
	if _, ok := for_("zai", "glm-5.3").(compaction.One); !ok || len(notes) != 0 {
		t.Fatalf("empty config: %T notes = %q", for_("zai", "glm-5.3"), notes)
	}
}
