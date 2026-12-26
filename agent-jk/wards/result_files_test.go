package wards

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveWardResultIsContainedAndImmutable(t *testing.T) {
	base := t.TempDir()
	ward := filepath.Join(base, "notes")
	if err := os.Mkdir(ward, 0o700); err != nil {
		t.Fatal(err)
	}
	v, err := Open(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"result":"first"}`)
	path, err := v.SaveWardResult(t.Context(), "notes", "msg-example", body)
	if err != nil || path != "outputs/msg-example.json" {
		t.Fatalf("save: %q %v", path, err)
	}
	if retry, err := v.SaveWardResult(t.Context(), "notes", "msg-example", body); err != nil || retry != path {
		t.Fatalf("retry: %q %v", retry, err)
	}
	if _, err := v.SaveWardResult(t.Context(), "notes", "msg-example", []byte(`{"changed":true}`)); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrite: %v", err)
	}
	if _, err := v.SaveWardResult(t.Context(), "notes", "../escape", body); err == nil {
		t.Fatal("path escape accepted")
	}
	if data, err := os.ReadFile(filepath.Join(ward, path)); err != nil || string(data) != string(body) {
		t.Fatalf("saved data: %q %v", data, err)
	}
}
