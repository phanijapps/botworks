package registry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSharedSkillRegistry(t *testing.T) {
	managed, shared := t.TempDir(), t.TempDir()
	write := func(root, name, body string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: "+body+"\n---\n"+body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(managed, "duplicate", "managed")
	write(shared, "duplicate", "shared")
	write(shared, "external", "external")
	r := New()
	dirs := Dirs{Skills: managed, SharedSkills: shared, SharedSkillsEnabled: true}
	r.LoadAll(dirs)
	if got := r.Snapshot().Skills; len(got) != 2 || got["duplicate"].Shared || !got["external"].Shared {
		t.Fatalf("inventory: %+v", got)
	}
	if _, err := r.UpdateSkill("external", "", "updated", "updated"); !hasMutCode(err, ErrProtected) {
		t.Fatalf("update: %v", err)
	}
	if _, err := r.UpdateSkill("external", "rename", "updated", "updated"); !hasMutCode(err, ErrProtected) {
		t.Fatalf("rename: %v", err)
	}
	if err := r.DeleteSkill("external"); !hasMutCode(err, ErrProtected) {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shared, "external", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	watcher, err := r.Watch(t.Context(), dirs)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Close()
	r.EnableSharedSkills(false)
	if _, ok := r.Snapshot().Skills["external"]; ok {
		t.Fatal("disabled skill discovered")
	}
	r.EnableSharedSkills(true)
	write(shared, "new-skill", "new")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if r.Snapshot().Skills["new-skill"].Shared {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !r.Snapshot().Skills["new-skill"].Shared {
		t.Fatal("watcher missed shared addition")
	}
	if err := r.DeleteSkill("duplicate"); err != nil {
		t.Fatal(err)
	}
	if !r.Snapshot().Skills["duplicate"].Shared {
		t.Fatal("shared fallback not revealed")
	}
}

func TestSharedSkillAliasesAreProtected(t *testing.T) {
	managed, shared, packageDir := t.TempDir(), t.TempDir(), t.TempDir()
	manifest := filepath.Join(packageDir, "SKILL.md")
	original := []byte("---\nname: alias\ndescription: Shared alias\n---\nOriginal")
	if err := os.WriteFile(manifest, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(packageDir, filepath.Join(shared, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(packageDir, filepath.Join(managed, "alias")); err != nil {
		t.Fatal(err)
	}
	r := New()
	r.LoadAll(Dirs{Skills: managed, SharedSkills: shared, SharedSkillsEnabled: true})
	if !r.Snapshot().Skills["alias"].Shared {
		t.Fatal("managed alias was not classified as shared")
	}
	if _, err := r.UpdateSkill("alias", "", "Changed", "Changed"); !hasMutCode(err, ErrProtected) {
		t.Fatalf("alias update: %v", err)
	}
	if err := r.DeleteSkill("alias"); !hasMutCode(err, ErrProtected) {
		t.Fatalf("alias delete: %v", err)
	}
	r.EnableSharedSkills(false)
	if _, exists := r.Snapshot().Skills["alias"]; exists {
		t.Fatal("disabled alias remained discoverable")
	}
	// A managed root symlink must not admit new writes into the shared library.
	rootAlias := filepath.Join(t.TempDir(), "skills")
	if err := os.Symlink(shared, rootAlias); err != nil {
		t.Fatal(err)
	}
	r.LoadAll(Dirs{Skills: rootAlias, SharedSkills: shared, SharedSkillsEnabled: true})
	if _, err := r.CreateSkill("new", "New", "New"); !hasMutCode(err, ErrProtected) {
		t.Fatalf("aliased root create: %v", err)
	}
	if raw, err := os.ReadFile(manifest); err != nil || string(raw) != string(original) {
		t.Fatalf("shared package changed: %v", err)
	}
}
