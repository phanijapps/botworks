package surface

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRunAttachmentCannotEscapeItsDirectories(t *testing.T) {
	home := t.TempDir()
	run := filepath.Join(home, "runs", "default")
	dir := filepath.Join(run, ".attachments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), []byte("photo fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalHome, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}
	root, err := OpenRunAttachmentRoot(run, originalHome)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := ReadAttachment(root, "photo.png", 64)
	if err != nil || string(data) != "photo fixture" {
		t.Fatalf("attachment unreadable: %q %v", data, err)
	}
	if _, err := ReadAttachment(root, "../photo.png", 64); err == nil {
		t.Fatal("attachment read accepted a relative escape")
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(run, filepath.Join(home, "runs", "linked")); err != nil {
			t.Fatal(err)
		}
		if linked, err := OpenRunAttachmentRoot(filepath.Join(home, "runs", "linked"), originalHome); err == nil {
			_ = linked.Close()
			t.Fatal("attachment read followed a symlinked run directory")
		}
	}
	replacement := filepath.Join(t.TempDir(), "runs", "default")
	if err := os.MkdirAll(replacement, 0o700); err != nil {
		t.Fatal(err)
	}
	if unexpected, err := OpenRunAttachmentRoot(replacement, originalHome); err == nil {
		_ = unexpected.Close()
		t.Fatal("attachment root accepted a replacement daemon home")
	}
}
