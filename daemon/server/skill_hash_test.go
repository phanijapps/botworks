package server

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

// TestListSkillsCarriesTheContentHash (S2b): a listed skill carries the
// SHA-256 of its SKILL.md — the bytes the chat's row indexes — and nothing
// when the file cannot be read.
func TestListSkillsCarriesTheContentHash(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "alpha")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("---\nname: alpha\ndescription: Does alpha\n---\n\nDo the thing.\n")
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	want := hex.EncodeToString(sum[:])
	// the record the registry parsed carries the digest of those bytes
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Skills: root})
	spec := reg.Snapshot().Skills["alpha"]
	view := skillView("alpha", spec)
	if view.ContentHash == nil || *view.ContentHash != want {
		t.Fatalf("the listed hash is the digest of the parsed bytes: %+v want %s", view.ContentHash, want)
	}
	// the same bytes the registry's index hashes for the chat's rows
	rows, errs := registry.ScanSkillDir(root, "user")
	if len(errs) > 0 || len(rows) != 1 || rows[0].ContentHash != want {
		t.Fatalf("the index and the listing agree on the hash: %+v %v", rows, errs)
	}
	// a parsed record parsed again after the file changed disagrees with the listing's digest
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: alpha\ndescription: Changed\n---\n\nOther.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, _ := registry.ScanSkillDir(root, "user"); again[0].ContentHash == *view.ContentHash {
		t.Fatal("the listing's digest describes the bytes the menu parsed, not whatever the file says later")
	}
	missing := skillView("gone", registry.SkillSpec{Name: "gone", Description: "Does nothing", Path: filepath.Join(dir, "nope")})
	if missing.ContentHash != nil {
		t.Fatalf("an unreadable file leaves the hash absent: %+v", missing.ContentHash)
	}
	if bare := skillView("bare", registry.SkillSpec{Name: "bare", Description: "No directory"}); bare.ContentHash != nil {
		t.Fatalf("no directory, no hash: %+v", bare.ContentHash)
	}
}
