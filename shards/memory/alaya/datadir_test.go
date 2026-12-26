package alaya

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// DataDir (rename-khosha-alaya D-A3, two generations): the most recent
// legacy directory present becomes alaya/; the older one is left and
// reported; alaya/ present → nothing is touched; a fresh home names
// alaya/ and creates nothing; a legacy path never reappears.
func TestDataDirTakesTheMostRecentLegacyDirectory(t *testing.T) {
	seed := func(home, name string) string {
		dir := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Join(dir, "db"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "db", "marker"), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	readMarker := func(dir string) string {
		b, err := os.ReadFile(filepath.Join(dir, "db", "marker"))
		if err != nil {
			t.Fatalf("the contents must move with the directory: %v", err)
		}
		return string(b)
	}

	// khosha/ only → alaya/
	home := t.TempDir()
	seed(home, "khosha")
	dir, err := DataDir(home)
	if err != nil || dir != filepath.Join(home, DirName) {
		t.Fatalf("dir = %q err = %v", dir, err)
	}
	if readMarker(dir) != "khosha" {
		t.Fatal("the khosha directory must have been renamed")
	}
	if left := LegacyDirs(home); len(left) != 0 {
		t.Fatalf("leftovers = %v", left)
	}

	// chitta/ only → alaya/
	home = t.TempDir()
	seed(home, "chitta")
	if dir, _ = DataDir(home); dir != filepath.Join(home, DirName) || readMarker(dir) != "chitta" {
		t.Fatalf("the older legacy directory must be taken when it is the only one: %q", dir)
	}

	// both legacy → the recent one (khosha) is taken, chitta/ is left and reported
	home = t.TempDir()
	seed(home, "khosha")
	seed(home, "chitta")
	if dir, _ = DataDir(home); readMarker(dir) != "khosha" {
		t.Fatal("with both legacy directories the most recent one must be taken")
	}
	if left := LegacyDirs(home); len(left) != 1 || !strings.HasPrefix(left[0], "chitta/ (db last written ") {
		t.Fatalf("the older legacy directory must be left and reported with its db's date: %v", left)
	}

	// alaya/ present → nothing is touched, the leftover is reported
	home = t.TempDir()
	seed(home, "alaya")
	seed(home, "khosha")
	if dir, _ = DataDir(home); readMarker(dir) != "alaya" {
		t.Fatal("an existing alaya directory must be used as is")
	}
	if _, err := os.Stat(filepath.Join(home, "khosha")); err != nil {
		t.Fatalf("a legacy directory next to alaya/ must not be removed: %v", err)
	}
	if left := LegacyDirs(home); len(left) != 1 || !strings.HasPrefix(left[0], "khosha/") {
		t.Fatalf("leftovers = %v", left)
	}

	// a fresh home names alaya/ and creates nothing
	fresh := t.TempDir()
	if d, _ := DataDir(fresh); d != filepath.Join(fresh, DirName) {
		t.Fatalf("d = %q", d)
	}
	for _, name := range append([]string{DirName}, legacyDirNames...) {
		if _, err := os.Stat(filepath.Join(fresh, name)); !os.IsNotExist(err) {
			t.Fatalf("%s/ must not be created by DataDir (Open creates alaya/; the legacy names never): %v", name, err)
		}
	}
	if left := LegacyDirs(fresh); len(left) != 0 {
		t.Fatalf("leftovers on a fresh home = %v", left)
	}
}
