package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharedSkillSourcePreference(t *testing.T) {
	home := t.TempDir()
	osHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	root, enabled, err := SharedSkillSource(home)
	if err != nil || enabled || root != filepath.Join(osHome, ".agents", "skills") {
		t.Fatalf("isolated source: %q %v %v", root, enabled, err)
	}
	if err := SaveSharedSkillSource(home, true); err != nil {
		t.Fatal(err)
	}
	if _, enabled, err := SharedSkillSource(home); err != nil || !enabled {
		t.Fatalf("saved setting: %v %v", enabled, err)
	}
	if err := SaveSharedSkillSource(home, false); err != nil {
		t.Fatal(err)
	}
	if _, enabled, err := SharedSkillSource(home); err != nil || enabled {
		t.Fatalf("disabled setting: %v %v", enabled, err)
	}
}
