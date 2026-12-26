package ladybug

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The lookup order (cli-lifecycle D-M5): the override, then next to the
// binary (two levels), then the working-directory walk; an empty exe dir
// skips the exe entries instead of degrading into the cwd's first entry.
func TestResolveVendoredOrder(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "daemon")  // any exe dir; the walk is relative to it
	other := filepath.Join(root, "other") // the override names the directory that holds the file itself
	for _, d := range []string{filepath.Join(exe, "third_party", "ladybug-ext"), filepath.Join(root, "bin", "..", "third_party", "ladybug-ext"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "libfts.lbug_extension"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := ExtensionDir
	t.Cleanup(func() { ExtensionDir = old })

	// the exe dir outranks the cwd walk; the ../ variant covers daemon/bin/zbotd
	if got := resolveVendoredFrom(exe, "libfts.lbug_extension"); got != filepath.Join(exe, "third_party", "ladybug-ext", "libfts.lbug_extension") {
		t.Fatalf("got %q, want the exe dir's third_party", got)
	}
	if got := resolveVendoredFrom(filepath.Join(root, "bin"), "libfts.lbug_extension"); got != filepath.Join(root, "third_party", "ladybug-ext", "libfts.lbug_extension") {
		t.Fatalf("got %q, want ../third_party next to the binary", got)
	}
	// a non-existent exe dir behaves exactly like no exe dir: the cwd walk decides
	// (from this package's working directory the real ../../../third_party answers)
	if a, b := resolveVendoredFrom(filepath.Join(root, "a", "b", "nowhere"), "libfts.lbug_extension"), resolveVendoredFrom("", "libfts.lbug_extension"); a != b || a == "" {
		t.Fatalf("a missing exe dir must fall through to the cwd walk: %q vs %q", a, b)
	}
	// an empty exe dir: every cwd-walk entry is ABSOLUTE (the walk climbs
	// from the real working directory), so nothing depends on the package's
	// depth in the tree. The nearest ancestor comes first.
	seen := 0
	for _, d := range vendoredDirs("") {
		if !filepath.IsAbs(d) {
			t.Fatalf("a relative entry for an empty exe dir — the walk must be absolute: %q", d)
		}
		if strings.HasSuffix(d, filepath.Join("third_party", "ladybug-ext")) {
			seen++
		}
	}
	if seen == 0 {
		t.Fatal("no ancestor third_party/ladybug-ext candidates in the cwd walk")
	}
	// the override wins over everything
	ExtensionDir = other
	if got := resolveVendoredFrom(exe, "libfts.lbug_extension"); got != filepath.Join(other, "libfts.lbug_extension") {
		t.Fatalf("got %q, want the override's file", got)
	}
	ExtensionDir = old
	// the real caller finds the vendored file from this package's cwd
	if got := resolveVendored("libfts.lbug_extension"); got == "" {
		t.Fatal("resolveVendored found nothing from the test's working directory")
	}
}
