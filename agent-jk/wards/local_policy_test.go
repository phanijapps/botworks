package wards

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLocalOnlyFailsClosedOnInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	if local, err := ReadLocalOnly(dir); err != nil || local {
		t.Fatalf("absent config: %t %v", local, err)
	}
	configDir := filepath.Join(dir, ".zbot")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(path, []byte("local_only: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if local, err := ReadLocalOnly(dir); err != nil || !local {
		t.Fatalf("local config: %t %v", local, err)
	}
	if err := os.WriteFile(path, []byte("local_only: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLocalOnly(dir); err == nil {
		t.Fatal("malformed policy silently allowed")
	}
}
