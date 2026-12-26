package alaya

import (
	"fmt"
	"os"
	"path/filepath"

	"zbot/zh/domain"

	// The cgo LadybugDB binding is confined to this subtree (boundary
	// grep: go-ladybug is imported only here and in internal/ladybug).
	"zbot/shard/memory/alaya/internal/ladybug"
)

// SetExtensionDir names the directory that holds the vendored LadybugDB
// extension files (libfts / libvector): a configured directory wins over
// the exe-dir and working-directory walks (daemon-parity-2 D-N2; the
// config key `alaya.extension_dir`). Empty keeps the walks. Call before
// Open.
func SetExtensionDir(dir string) { ladybug.ExtensionDir = dir }

// Options configures Open.
type Options struct {
	// Bus is the optional eventbus; alaya events are best-effort.
	Bus domain.EventBus
	// EmbeddingDim fixes the vector dimension at database creation
	// (default 384). A later open with a different dimension fails with
	// a typed unavailable error — never a silent re-index.
	EmbeddingDim int
}

// DirName is the alaya database directory under the daemon's data
// directory. legacyDirNames are what it was called before, most recent
// first (rename-chitta-khosha D-K3, rename-khosha-alaya D-A3).
const (
	DirName        = "alaya"
	firstLegacyDir = "khosha"
	prevLegacyDir  = "chitta"
)

var legacyDirNames = []string{firstLegacyDir, prevLegacyDir}

// DataDir resolves the alaya database directory under dataDir and
// performs the one-time legacy rename: when <dataDir>/alaya is absent,
// the most recent legacy directory present is renamed to it (khosha/,
// else chitta/ — one rename on the same filesystem). Any legacy
// directory that still exists afterwards is reported by LegacyDirs so
// the caller can log it; it is never removed. The daemon has NO lock —
// by convention one daemon per home: stop every daemon before the first
// start of the renamed build. A legacy path is never re-created.
func DataDir(dataDir string) (string, error) {
	dir := filepath.Join(dataDir, DirName)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		return dir, nil // present (or unreadable — Open will say so)
	}
	for _, name := range legacyDirNames {
		legacy := filepath.Join(dataDir, name)
		if _, lerr := os.Stat(legacy); lerr != nil {
			continue
		}
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			return "", fmt.Errorf("alaya: ensure %s: %w", dataDir, err)
		}
		if err := os.Rename(legacy, dir); err != nil {
			return "", fmt.Errorf("alaya: rename %s to %s: %w", legacy, dir, err)
		}
		break
	}
	return dir, nil
}

// LegacyDirNames returns the pre-rename directory names, most recent first
// (for checks that must run BEFORE DataDir's rename).
func LegacyDirNames() []string { return append([]string(nil), legacyDirNames...) }

// LegacyDirs lists the legacy directories that still exist under dataDir,
// each with the modification time of its database file (so a leftover
// can be told from real data at a glance). They are left untouched:
// alaya/ was already there, or an older one was not the one renamed.
// The caller logs them — never "remove", always "check which holds
// your data".
func LegacyDirs(dataDir string) []string {
	var found []string
	for _, name := range legacyDirNames {
		dir := filepath.Join(dataDir, name)
		if info, err := os.Stat(filepath.Join(dir, "db")); err == nil {
			found = append(found, fmt.Sprintf("%s/ (db last written %s)", name, info.ModTime().UTC().Format("2006-01-02 15:04 UTC")))
		} else if _, err := os.Stat(dir); err == nil {
			found = append(found, name+"/ (no db file)")
		}
	}
	return found
}

// Open opens (creating if needed) the alaya database at dir and returns
// the System implementing both seams (memory + knowledge). The daemon's
// composition root calls this per the `alaya:` config section — with
// the directory resolved by DataDir, never by filepath.Join(dataDir,
// "alaya"): a second composition root that skipped DataDir would leave
// a pre-rename directory orphaned without a word.
func Open(dir string, opts Options) (*System, error) {
	drv, err := ladybug.Open(dir, opts.EmbeddingDim)
	if err != nil {
		return nil, err
	}
	return &System{store: drv, bus: opts.Bus}, nil
}

// OpenInMemory builds a System over the in-process fake driver —
// test/tooling surface (no cgo, no disk). Production uses Open.
func OpenInMemory(bus domain.EventBus) (*System, error) {
	return newFakeSystem(bus), nil
}
