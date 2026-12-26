package wardtools

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWardAttachmentPinsIdentityAndRejectsEscapes(t *testing.T) {
	host, vault := newTestHost(t)
	defer host.Leave()
	ward := filepath.Join(vault.Root(), "stock-analysis")
	dir := filepath.Join(ward, attachmentFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sample.png")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	identity, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if data, err := host.ReadWardAttachment(identity, "sample.png", 64); err != nil || string(data) != "fixture" {
		t.Fatalf("could not read attachment: %v", err)
	}
	badNames := []string{"../sample.png", path, "other/example.png"}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(path, filepath.Join(dir, "link.png")); err != nil {
			t.Fatal(err)
		}
		badNames = append(badNames, "link.png")
	}
	for _, name := range badNames {
		if _, err := host.ReadWardAttachment(identity, name, 64); err == nil {
			t.Errorf("accepted escaped attachment %q", name)
		}
	}
	if err := os.Rename(ward, ward+"-previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.ReadWardAttachment(identity, "sample.png", 64); err == nil {
		t.Fatal("accepted an attachment from a replacement ward")
	}
}

func TestWardAttachmentRefusesReplacementBeforeFirstSourceRead(t *testing.T) {
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			if kind == "symlink" && runtime.GOOS == "windows" {
				t.Skip("creating symlinks requires Windows developer mode or administrator privileges")
			}
			host, vault := newTestHost(t)
			defer host.Leave()
			if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(vault.Root(), "stock-analysis")
			if err := os.Rename(path, path+"-previous"); err != nil {
				t.Fatal(err)
			}
			if kind == "symlink" {
				if err := os.Symlink(t.TempDir(), path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := host.SourceIdentity(); err == nil {
				t.Fatalf("pinned the replacement %s", kind)
			}
		})
	}
}
