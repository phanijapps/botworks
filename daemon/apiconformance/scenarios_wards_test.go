package apiconformance

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFirstCredentialLikeLine: the storage rule's "never in files" scan
// finds a credential VALUE and ignores an empty field, a comment, and
// the databases (which are scanned by nothing).
func TestFirstCredentialLikeLine(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, d := range []string{"providers", "data"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "providers", "p.yaml"), []byte("name: p\napi_key: \"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hit := firstCredentialLikeLine(root); hit != "" {
		t.Fatalf("an empty api_key is not a leak; hit %s", hit)
	}
	leak := filepath.Join(root, "providers", "q.yaml")
	if err := os.WriteFile(leak, []byte("# token: commented-out is not a value?\nname: q\n  secret: hunter2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hit := firstCredentialLikeLine(root)
	if hit != leak+":3" {
		t.Fatalf("want %s:3, got %q", leak, hit)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "alaya.db"), []byte("api_key: sk-abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "providers", "q.yaml")); err != nil {
		t.Fatal(err)
	}
	if hit := firstCredentialLikeLine(root); hit != "" {
		t.Fatalf("a database is not scanned as text; hit %s", hit)
	}
}
