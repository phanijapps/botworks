package boot

import (
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// TestEngineGetsSkillRoots (S6): the engine's roots are the chat plane's —
// the home, the shared root while enabled, the ward's primary or legacy
// folder — with the ward asked at admission, so a ward entered after the
// tools were built is honoured, and one left is not.
func TestEngineGetsSkillRoots(t *testing.T) {
	home, ward := t.TempDir(), t.TempDir()
	shared := t.TempDir()
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Skills: filepath.Join(home, "skills"), SharedSkills: shared, SharedSkillsEnabled: true})
	var active *domain.WardView
	kit := &engineKit{activeWardView: func(string) *domain.WardView { return active }}
	roots := skillRootsDep(engineMountInputs{paths: config.Paths{Home: home}, reg: reg}, kit)("s")
	under := func(e registry.SkillEntry) (string, bool) { return roots(e) }

	if r, ok := under(registry.SkillEntry{Name: "u", Source: "user"}); !ok || r != filepath.Join(home, "skills") {
		t.Fatalf("user skills load under the home: %q %v", r, ok)
	}
	if r, ok := under(registry.SkillEntry{Name: "s", Source: "shared"}); !ok || r != shared {
		t.Fatalf("shared skills load under the shared root while enabled: %q %v", r, ok)
	}
	reg.EnableSharedSkills(false)
	if _, ok := under(registry.SkillEntry{Name: "s", Source: "shared"}); ok {
		t.Fatal("disabled, the shared source is closed")
	}
	primary := registry.SkillEntry{Name: "w", Source: "ward:thesis", Location: filepath.Join(ward, ".zbot", "skills", "w", "SKILL.md")}
	legacy := registry.SkillEntry{Name: "old", Source: "ward:thesis", Location: filepath.Join(ward, ".agents", "skills", "old", "SKILL.md")}
	if _, ok := under(primary); ok {
		t.Fatal("no ward entered: its skills are a closed source")
	}
	// the ward is entered after the roots were built — asked at admission
	active = &domain.WardView{Name: "thesis", Dir: ward}
	if r, ok := under(primary); !ok || r != filepath.Join(ward, ".zbot", "skills") {
		t.Fatalf("a ward's primary folder: %q %v", r, ok)
	}
	if r, ok := under(legacy); !ok || r != filepath.Join(ward, ".agents", "skills") {
		t.Fatalf("a ward's legacy folder, by its own containment check: %q %v", r, ok)
	}
	if _, ok := under(registry.SkillEntry{Name: "x", Source: "ward:notes", Location: filepath.Join(ward, ".zbot", "skills", "x", "SKILL.md")}); ok {
		t.Fatal("a row naming another ward is refused")
	}
	active = nil
	if _, ok := under(primary); ok {
		t.Fatal("the ward left: closed again")
	}
}
