package noclobber

import (
	"os"
	"testing"
)

func TestInstallFileAndReplaceFile(t *testing.T) {
	dir := t.TempDir()
	path, err := InstallFile(dir, "coder.yaml", []byte("name: coder\n"))
	if err != nil {
		t.Fatalf("InstallFile: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "name: coder\n" {
		t.Fatalf("read back: %q %v", got, err)
	}
	if _, err := InstallFile(dir, "coder.yaml", []byte("name: other\n")); !IsExist(err) {
		t.Fatalf("second InstallFile must fail with IsExist, got %v", err)
	}
	if err := ReplaceFile(path, []byte("name: updated\n")); err != nil {
		t.Fatalf("ReplaceFile: %v", err)
	}
	got, err = os.ReadFile(path)
	if err != nil || string(got) != "name: updated\n" {
		t.Fatalf("read after replace: %q %v", got, err)
	}
}
