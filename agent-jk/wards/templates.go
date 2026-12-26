package wards

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// templateFS embeds the archetype templates (the same pattern as the
// example agents): generic (freeform knowledge) and research (four
// things: AGENTS.md, wiki/, src/, .attachments/). Embedded so the daemon needs no
// external assets; seeded write-once — user-owned after first write.
//
//go:embed all:templates/generic all:templates/research
var templateFS embed.FS

// templateV1FS embeds the research archetype exactly as seeded before 28
// (the eleven-entry tree) — for the comparison that carries an unmodified
// older template forward; never seeded from.
//
//go:embed all:templates_v1/research
var templateV1FS embed.FS

// templatesDir is the vault's machinery directory holding the archetype
// templates. Dot-prefixed so Index skips it; wards.Bootstrap is its only
// writer — for files that do not exist yet, except that it carries the
// research template's seed-identical files in place
// (upgradeResearchTemplate).
const templatesDir = ".templates"

// gitignoreStarter lands at the vault root on first bootstrap: a hint
// for users who git-init their vault (wards are user data; versioning
// them is the user's choice).
const gitignoreStarter = `# Wards are user data, not daemon state (Karta vault).
# This vault is yours: git-init it, sync it, or leave it plain — Karta
# only reads and lints it.
`

// Archetypes lists the seeded archetype names (sorted). Ward creation
// (slice 3) copies from .templates/<name>/.
func Archetypes() []string { return []string{"generic", "research"} }

// Bootstrap creates the vault directory when missing and seeds the
// archetype templates plus the .gitignore starter. NEVER overwrites:
// files are created with O_EXCL — anything that already exists (a user
// edit, a concurrent writer, even a dangling symlink) is left untouched
// — so hand edits and customizations survive re-bootstrap forever
// (spec scenario). The one exception is the research template's carry
// (28): its seed-identical AGENTS.md and ward-conf.yaml are rewritten in
// place when the tree is still exactly the earlier seed.
func Bootstrap(ctx context.Context, vaultRoot string) error {
	tmplDir := filepath.Join(vaultRoot, templatesDir)
	if err := os.MkdirAll(tmplDir, 0o755); err != nil {
		return fmt.Errorf("wards: bootstrap vault %s: %w", vaultRoot, err)
	}
	researchCurrent, err := upgradeResearchTemplate(ctx, tmplDir)
	if err != nil {
		return err
	}
	if err := fs.WalkDir(templateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("wards: walk templates: %w", err)
		}
		if d.IsDir() {
			return nil
		}
		// 28: a research template the carry refused is the owner's older
		// tree — none of the new entries are seeded beside its old ones
		// (a ward created from it would not lint against its own conf)
		if !researchCurrent && strings.HasPrefix(path, "templates/research/") {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("wards: bootstrap: %w", err)
		}
		// templates/<archetype>/<file> → <vaultRoot>/.templates/<archetype>/<file>
		rel := filepath.ToSlash(path[len("templates/"):])
		dest := filepath.Join(tmplDir, filepath.FromSlash(rel))
		return seedFile(dest, path)
	}); err != nil {
		return err
	}
	return seedFile(filepath.Join(vaultRoot, ".gitignore"), "")
}

// upgradeResearchTemplate carries the research archetype forward (28): a
// vault whose .templates/research holds only pre-28 files, each still
// byte-identical to the seed (or already the new text — a carry that was
// interrupted resumes), gets the new tree: the files the new template no
// longer has are removed, the changed ones rewritten crash-atomically,
// the new ones seed right after. Anything the owner touched or extended
// is left alone, as is every ward. It reports whether the tree is the
// current one (absent, empty, carried or fresh) — the seeding walk adds
// to it only then. A carry that cannot write leaves the tree as it is,
// with a notice: boot never fails on it.
func upgradeResearchTemplate(ctx context.Context, tmplDir string) (current bool, err error) {
	const root = "templates_v1/research/"
	dir := filepath.Join(tmplDir, "research")
	v1 := map[string][]byte{}
	if err := fs.WalkDir(templateV1FS, "templates_v1/research", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := templateV1FS.ReadFile(path)
		if err != nil {
			return err
		}
		v1[filepath.ToSlash(path[len(root):])] = raw
		return nil
	}); err != nil {
		return false, fmt.Errorf("wards: walk the earlier research template: %w", err)
	}
	freshOf := map[string][]byte{}
	if err := fs.WalkDir(templateFS, "templates/research", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := templateFS.ReadFile(path)
		if err != nil {
			return err
		}
		freshOf[filepath.ToSlash(path[len("templates/research/"):])] = raw
		return nil
	}); err != nil {
		return false, fmt.Errorf("wards: walk the research template: %w", err)
	}
	onDisk := map[string]bool{}
	alreadyNew := map[string]bool{} // a file that already carries the new text
	unmodified, present := true, true
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == dir {
				present = false // nothing seeded yet
				return filepath.SkipAll
			}
			unmodified = false // unreadable: not ours to judge
			return filepath.SkipAll
		}
		if path == dir {
			if !d.IsDir() {
				unmodified = false // a file where the directory belongs: not ours
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() {
			relDir := filepath.ToSlash(path[len(dir)+1:])
			holds := func(set map[string][]byte) bool { // a directory with a file of the tree below it
				for k := range set {
					if strings.HasPrefix(k, relDir+"/") {
						return true
					}
				}
				return false
			}
			if !holds(v1) && !holds(freshOf) {
				unmodified = false // an extra directory (empty, or one the owner filled)
				return filepath.SkipAll
			}
			return nil
		}
		rel := filepath.ToSlash(path[len(dir)+1:])
		if strings.HasPrefix(d.Name(), ".carry-") && strings.HasSuffix(d.Name(), ".tmp") {
			return nil // ours, from an interrupted rewrite; removed below
		}
		if !d.Type().IsRegular() {
			unmodified = false // a symlink is not ours to replace
			return filepath.SkipAll
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			unmodified = false
			return filepath.SkipAll
		}
		old, inV1 := v1[rel]
		fresh, inFresh := freshOf[rel]
		switch {
		case inV1 && bytes.Equal(raw, old), inFresh && bytes.Equal(raw, fresh):
			onDisk[rel] = true // the seed's, or already carried
			alreadyNew[rel] = inFresh && bytes.Equal(raw, fresh) && (!inV1 || !bytes.Equal(raw, old))
		default:
			unmodified = false // an extra or empty file, or the owner's edit
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("wards: read .templates/research: %w", err)
	}
	if !present || (unmodified && len(onDisk) == 0) {
		// nothing seeded yet, or an emptied directory: the walk seeds the
		// current tree — once v1's empty directories and our own interrupted
		// temp files are gone
		for _, sub := range []string{"apps", "reports"} {
			_ = os.Remove(filepath.Join(dir, sub))
		}
		removeCarryTemps(dir)
		return true, nil
	}
	if !unmodified {
		return false, nil // the owner's: not carried, and not seeded into
	}
	// a write that fails below leaves the tree v1 — never a failed boot
	// (before 28 this template seeded write-once and never blocked one)
	stuck := func(err error) (bool, error) {
		log.Printf("zbotd: wards: .templates/research was not carried forward (left as it is): %v", err)
		return false, nil
	}
	for rel, old := range v1 {
		if err := ctx.Err(); err != nil {
			return false, fmt.Errorf("wards: carry the research template: %w", err)
		}
		dest := filepath.Join(dir, filepath.FromSlash(rel))
		fresh, inFresh := freshOf[rel]
		if !inFresh {
			// the new template no longer has it (the v1 pages and dirs)
			if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
				return stuck(fmt.Errorf("remove %s: %w", dest, err))
			}
			continue
		}
		if bytes.Equal(fresh, old) || alreadyNew[rel] {
			continue // unchanged upstream, or carried by an earlier boot
		}
		// unmodified and changed upstream (AGENTS.md, ward-conf.yaml): the
		// new text lands once, crash-atomically, in the file's own mode
		info, err := os.Stat(dest)
		if os.IsNotExist(err) {
			continue // deleted by the owner: the seeding walk fills it back
		}
		if err != nil {
			return stuck(err)
		}
		mode := info.Mode().Perm()
		tmp, err := os.CreateTemp(dir, ".carry-*.tmp")
		if err != nil {
			return stuck(err)
		}
		tmpName := tmp.Name()
		defer func() { _ = os.Remove(tmpName) }()
		if _, err := tmp.Write(fresh); err != nil {
			tmp.Close()
			return stuck(err)
		}
		if err := tmp.Close(); err != nil {
			return stuck(err)
		}
		if err := os.Chmod(tmpName, mode); err != nil {
			return stuck(err)
		}
		if err := os.Rename(tmpName, dest); err != nil {
			return stuck(err)
		}
	}
	for _, sub := range []string{"apps", "reports"} {
		_ = os.Remove(filepath.Join(dir, sub)) // empty now; not an error when absent (or already removed)
	}
	removeCarryTemps(dir)
	return true, nil
}

// removeCarryTemps drops the carry's own interrupted temp files.
func removeCarryTemps(dir string) {
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".carry-*.tmp"))
	for _, l := range leftovers {
		_ = os.Remove(l)
	}
}

// seedFile writes one embedded template file to dest only when dest does
// not exist, atomically: O_CREATE|O_EXCL never follows an existing file
// or symlink and never truncates. src "" seeds the .gitignore starter
// instead of an embedded file (kept inline: one line of guidance, not a
// template).
func seedFile(dest, src string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("wards: seed %s: %w", dest, err)
	}
	content := []byte(gitignoreStarter)
	if src != "" {
		raw, err := templateFS.ReadFile(src)
		if err != nil {
			return fmt.Errorf("wards: seed %s: %w", dest, err)
		}
		content = raw
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil // user-owned after first write — never overwrite
		}
		return fmt.Errorf("wards: seed %s: %w", dest, err)
	}
	if _, err := f.Write(content); err != nil {
		f.Close() // best-effort close on the error path; the file stays partial-but-owned
		return fmt.Errorf("wards: seed %s: %w", dest, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("wards: seed %s: %w", dest, err)
	}
	return nil
}
