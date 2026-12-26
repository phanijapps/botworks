// Command lbug-setup vendors the LadybugDB extension libraries (fts, vector)
// into third_party/ladybug-ext and warms the engine's own extension cache
// (~/.lbdb/extension), so the daemon never downloads at runtime
// (local-first). Run via `task setup:alaya`, after the driver and its
// engine library are in place (the task does those first).
//
// How the engine finds extensions (learned the hard way, twice):
//
//   - At runtime the engine LOADs an official extension only from its own
//     cache, ~/.lbdb/extension/<dir-version>/<os>_<arch>/<name>/, and refuses
//     one that is not there; the vendored copy is dlopened by the memory
//     shard for symbol resolution only. So the vendored files must be the
//     very bytes the engine installed.
//   - <dir-version> is the ENGINE's notion, not `CALL db_version()`: engine
//     0.22.3 installs under 0.22.0/. Keying the copy on db_version vendored
//     nothing (10's fresh-clone test caught it).
//
// So this tool does not guess the directory. It asks the engine: it runs
// INSTALL + LOAD once using a scratch connection home_directory, where the only directory that can exist is the
// engine's own, and copies from there. It then warms the real cache and
// verifies the real cache's files are byte-identical to what it vendored —
// a mismatch fails, because the runtime would dlopen one binary while the
// engine loads another.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	lbug "github.com/LadybugDB/go-ladybug"
)

// extensions are the official extensions the memory shard loads, in the
// order its driver loads them (fts: Okapi BM25 keyword lane; vector: the
// native vector index).
var extensions = []string{"fts", "vector"}

func main() {
	outDir := "third_party/ladybug-ext"
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}
	realHome, err := os.UserHomeDir()
	if err != nil {
		fatal(fmt.Errorf("home directory: %w", err))
	}
	scratchHome, err := os.MkdirTemp("", "lbug-setup-home-*")
	if err != nil {
		fatal(err)
	}
	defer func() { _ = os.RemoveAll(scratchHome) }()

	// 1. Discovery under a scratch connection home: the engine installs into the one
	//    directory it believes in, and LOAD proves each one is loadable.
	engineVersion, dirVersion, files, err := installAndCollect(scratchHome, "")
	if err != nil {
		fatal(err)
	}
	if len(files) != len(extensions) {
		fatal(fmt.Errorf("engine %s installed %d extension files under the scratch home (%s), expected %d: %v",
			engineVersion, len(files), scratchHome, len(extensions), files))
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fatal(err)
	}
	vendored := map[string]string{}
	for _, src := range files {
		dst := filepath.Join(outDir, filepath.Base(src))
		if err := copyFile(src, dst); err != nil {
			fatal(err)
		}
		vendored[filepath.Base(src)] = dst
		fmt.Printf("vendored %s (engine %s)\n", dst, engineVersion)
	}

	// 2. Warm the real cache — the runtime engine loads from here.
	_, _, realFiles, err := installAndCollect(realHome, dirVersion)
	if err != nil {
		fatal(err)
	}
	// 3. Verify: every vendored file has a byte-identical twin in the real
	//    cache. Same version, different bytes, would be two binaries in one
	//    process.
	real := map[string]string{}
	for _, f := range realFiles {
		real[filepath.Base(f)] = f
	}
	for name, v := range vendored {
		r, ok := real[name]
		if !ok {
			fatal(fmt.Errorf("the real cache %s has no %s after INSTALL — the runtime could not load it", cacheRoot(realHome), name))
		}
		if err := sameBytes(v, r); err != nil {
			fatal(err)
		}
	}
	fmt.Printf("ok: %s warmed, %s vendored (%d files)\n", cacheRoot(realHome), outDir, len(vendored))
}

// installAndCollect opens a scratch database using the specified connection home,
// INSTALLs and LOADs every extension, and returns the engine's version, the
// directory version it installed under, and the extension files. An empty
// dirVersion means "discover it here" (the scratch home); otherwise only
// that directory is read.
func installAndCollect(home, dirVersion string) (string, string, []string, error) {
	scratch, err := os.MkdirTemp("", "lbug-setup-*")
	if err != nil {
		return "", "", nil, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	db, err := lbug.OpenDatabase(filepath.Join(scratch, "db"), lbug.DefaultSystemConfig())
	if err != nil {
		return "", "", nil, fmt.Errorf("open scratch database: %w", err)
	}
	defer db.Close()
	conn, err := lbug.OpenConnection(db)
	if err != nil {
		return "", "", nil, fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	// Use the engine's own connection setting on every OS. Forward slashes
	// also avoid Windows path escape sequences in the Cypher string.
	escaped := strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(filepath.ToSlash(home))
	configured, err := conn.Query("CALL home_directory = '" + escaped + "'")
	if err != nil {
		return "", "", nil, fmt.Errorf("extension home: %w", err)
	}
	configured.Close()
	version, err := engineVersion(conn)
	if err != nil {
		return "", "", nil, err
	}
	for _, ext := range extensions {
		if res, err := conn.Query("INSTALL " + ext); err != nil {
			return "", "", nil, fmt.Errorf("engine %s: install %s: %w", version, ext, err)
		} else {
			res.Close()
		}
		if res, err := conn.Query("LOAD " + ext); err != nil {
			return "", "", nil, fmt.Errorf("engine %s: load %s: %w", version, ext, err)
		} else {
			res.Close()
		}
	}
	// Under the scratch home the engine's directory version is DISCOVERED
	// (exactly one directory can exist there). Under the real home it is
	// TAKEN from that discovery: a leftover directory from an older engine
	// must neither be vendored nor refuse an upgraded machine.
	if dirVersion == "" {
		matches, _ := filepath.Glob(filepath.Join(cacheRoot(home), "*", "*", "*", "lib*.lbug_extension"))
		byDir := map[string]bool{}
		for _, m := range matches {
			byDir[filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(m))))] = true // <dir-version>
		}
		switch len(byDir) {
		case 0:
			var have []string
			if ents, err := os.ReadDir(cacheRoot(home)); err == nil {
				for _, e := range ents {
					have = append(have, e.Name())
				}
			}
			return "", "", nil, fmt.Errorf("engine %s installed no extensions under %s (cache holds: %v) — INSTALL did not download; check the extension repository is reachable", version, cacheRoot(home), have)
		case 1:
			dirVersion = keys(byDir)[0]
		default:
			return "", "", nil, fmt.Errorf("engine %s left extensions in more than one version directory under %s (%v) — refusing to guess", version, cacheRoot(home), keys(byDir))
		}
	}
	matches, _ := filepath.Glob(filepath.Join(cacheRoot(home), dirVersion, "*", "*", "lib*.lbug_extension"))
	if len(matches) < len(extensions) {
		return "", "", nil, fmt.Errorf("engine %s: the real cache %s/%s holds %d of %d extensions after INSTALL — delete that directory and run `task setup:alaya` again", version, cacheRoot(home), dirVersion, len(matches), len(extensions))
	}
	return version, dirVersion, matches, nil
}

// engineVersion returns the engine's own version via CALL db_version().
func engineVersion(conn *lbug.Connection) (string, error) {
	res, err := conn.Query("CALL db_version() RETURN *")
	if err != nil {
		return "", fmt.Errorf("read engine version: %w", err)
	}
	defer res.Close()
	if !res.HasNext() {
		return "", fmt.Errorf("read engine version: empty result")
	}
	row, err := res.Next()
	if err != nil {
		return "", fmt.Errorf("read engine version: %w", err)
	}
	defer row.Close()
	vals, err := row.GetAsSlice()
	if err != nil {
		return "", fmt.Errorf("read engine version: %w", err)
	}
	for _, v := range vals {
		if s, ok := v.(string); ok && s != "" {
			return s, nil
		}
	}
	return "", fmt.Errorf("read engine version: non-string result %v", vals)
}

func cacheRoot(home string) string { return filepath.Join(home, ".lbdb", "extension") }

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sameBytes(a, b string) error {
	ha, err := fileHash(a)
	if err != nil {
		return err
	}
	hb, err := fileHash(b)
	if err != nil {
		return err
	}
	if ha != hb {
		return fmt.Errorf("vendored %s (%s) and the engine cache's %s (%s) differ — refusing: the runtime would dlopen one binary while the engine loads another. Delete %s and run `task setup:alaya` again", a, ha, b, hb, filepath.Dir(b))
	}
	return nil
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:12], nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	_, err = io.Copy(out, in)
	return err
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "lbug-setup:", strings.TrimSpace(err.Error()))
	os.Exit(1)
}
