package wards

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestWardLocationLifecycle(t *testing.T) {
	base := t.TempDir()
	home, root := filepath.Join(base, "home"), filepath.Join(base, "vault")
	original := filepath.Join(base, "notes")
	for _, path := range []string{root, original} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	note := filepath.Join(original, "draft.md")
	if err := os.WriteFile(note, []byte("keep this"), 0o600); err != nil {
		t.Fatal(err)
	}
	move := func(from, to string) error {
		if _, err := os.Lstat(to); !os.IsNotExist(err) {
			return os.ErrExist
		}
		return os.Rename(from, to)
	}
	vault, err := OpenManaged(t.Context(), root, home, move)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := vault.RegisterWard(t.Context(), "notes", original, "adopt")
	if err != nil || registered.Location == nil {
		t.Fatalf("adopt: %+v %v", registered, err)
	}
	if _, err := vault.RegisterWard(t.Context(), "other", original, "adopt"); !errors.Is(err, domain.ErrWardLocationConflict) {
		t.Fatalf("duplicate path: %v", err)
	}
	outside := filepath.Join(base, "renamed")
	if err := move(original, outside); err != nil {
		t.Fatal(err)
	}
	if _, err := vault.Detail(t.Context(), "notes"); !errors.Is(err, domain.ErrWardOrphaned) {
		t.Fatalf("missing folder: %v", err)
	}
	if _, err := vault.RelocateWard(t.Context(), "notes", root, "relink"); !errors.Is(err, domain.ErrWardLocationConflict) {
		t.Fatalf("invalid relink: %v", err)
	}
	linked, err := vault.RelocateWard(t.Context(), "notes", outside, "relink")
	if err != nil || linked.Location.ID != registered.Location.ID {
		t.Fatalf("relink: %+v %v", linked, err)
	}
	location := filepath.Join(base, "final")
	if _, err := vault.RelocateWard(t.Context(), "notes", location, "move"); err != nil {
		t.Fatal(err)
	}
	vault, err = OpenManaged(t.Context(), root, home, move)
	if err != nil {
		t.Fatal(err)
	}
	if path, ok := vault.WardDir("notes"); !ok || path != location {
		t.Fatalf("reopen: %q %v", path, ok)
	}
	body, err := os.ReadFile(filepath.Join(location, "draft.md"))
	if err != nil || string(body) != "keep this" {
		t.Fatalf("adopted contents: %q %v", body, err)
	}
}
