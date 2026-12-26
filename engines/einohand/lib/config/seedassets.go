package config

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"path/filepath"

	"zbot/engine/einohand/lib/noclobber"
)

// seedFS embeds the example roster (the same go:embed pattern as the
// ward vault templates): delegation-ready agent seeds and prompt-craft
// skill seeds tuned from the operator's ~/Documents/zbot set. Seeded
// write-once — user-owned after first write.
//
//go:embed seedassets/agents seedassets/skills seedassets/prompts
var seedFS embed.FS

// seedExamples seeds the example roster: agents into agents/, skills
// into the top-level skills/ root (relocate-skills-hooks). Every file is published
// crash-atomically via link (see seedAsset) — an existing file (a user
// edit, a concurrent writer) is left untouched, and the seedRoster
// marker keeps deleted examples from resurrecting.
func seedExamples(ctx context.Context, paths Paths) error {
	// The compaction summary prompt (retain-session-history): lands once on
	// every home, fresh or marked, under its own marker so a later deletion
	// by the operator sticks. It is the summarizer's FORMAT only — never
	// mounted in any agent's system prompt.
	if err := seedCompactionPrompt(ctx, paths); err != nil {
		return err
	}
	if err := seedMethodPrompt(ctx, paths); err != nil {
		return err
	}
	// Migrate any legacy .md/.yml agent files into canonical .yaml before
	// seeding examples (crash-restartable; archives originals under data/legacy-agents/).
	if err := migrateAgentFilesToYAML(ctx, paths); err != nil {
		return err
	}
	// Agents+skills ride the roster marker (seed-operator-roster):
	// one marker written after BOTH walks, so the pair seeds as a unit.
	if markerExists(paths.Home, exampleRosterMarker) {
		// already seeded — deletions stay deleted
	} else if err := seedWalk(ctx, "seedassets/agents", paths.AgentsDir); err != nil {
		return err
	} else if err := seedWalk(ctx, "seedassets/skills", paths.SkillsDir); err != nil {
		return err
	} else if err := dropMarker(filepath.Join(paths.Home, exampleRosterMarker)); err != nil {
		return err
	}
	// The persona seeds carry their OWN marker: homes already marked by
	// the earlier roster change keep their deletions (the walk below never
	// runs for them) and receive each one-time upgrade by its own marker.
	if markerExists(paths.Home, personaSeedMarker) {
		// v2 (ward-v2-full-session): UPGRADE pre-v2 homes to the
		// operator's agentzero persona set — but only files that are
		// ABSENT (never shipped) or still EXACTLY the old neutral seed
		// (unmodified): user edits and deletions of PERSONALIZED files
		// are never clobbered or resurrected. That pass writes the CURRENT
		// seeds, so a pre-v2 home already holds the one engine's role.
		if !markerExists(paths.Home, personaSeedV2Marker) {
			if err := upgradePersonaSeeds(ctx, paths); err != nil {
				return err
			}
			if err := dropMarker(filepath.Join(paths.Home, personaSeedV2Marker)); err != nil {
				return err
			}
		}
		// the role's own one-time pass (40c): a v2 role this home still
		// carries unmodified becomes the one engine's role
		return upgradeRoleSeedV3(ctx, paths)
	}
	if err := seedWalk(ctx, "seedassets/prompts", paths.ConfigDir("prompts")); err != nil {
		return err
	}
	// An install without the persona marker seeds the current persona
	// directly (no clobber): the v2 upgrade marker drops so no re-seed
	// ever resurrects a later deletion.
	if err := dropMarker(filepath.Join(paths.Home, personaSeedV2Marker)); err != nil {
		return err
	}
	// The role's one-time pass runs here too: a v2 role a home carried
	// without its markers is upgraded, a role the walk just seeded is left
	// as it is, and the marker is written either way.
	if err := upgradeRoleSeedV3(ctx, paths); err != nil {
		return err
	}
	return dropMarker(filepath.Join(paths.Home, personaSeedMarker))
}

// upgradePersonaSeeds carries the three persona files to the operator
// set. In a MARKED home (the only homes that reach this path) all
// three were shipped once, so: present-but-UNMODIFIED neutral v1 seed
// → replace (crash-atomic temp+rename); present-and-user-modified →
// untouched; ABSENT → the user deleted it — deletions stick (D7).
func upgradePersonaSeeds(ctx context.Context, paths Paths) error {
	for name, oldBody := range personaV1Bodies {
		dst := filepath.Join(paths.ConfigDir("prompts"), name)
		raw, err := os.ReadFile(dst)
		if err != nil {
			continue // absent (deleted — sticks) or unreadable: leave alone
		}
		if string(raw) != oldBody {
			continue // user-modified: untouched
		}
		// Unmodified neutral seed: replace with the operator's,
		// crash-atomically (temp file + rename — an interrupted process
		// never strands a partial that later runs treat as user-owned).
		newBody, rerr := seedAssetFSRead(ctx, "seedassets/prompts/"+name)
		if rerr != nil {
			return rerr
		}
		tmp := dst + ".upgrade-tmp"
		if werr := os.WriteFile(tmp, []byte(newBody), 0o644); werr != nil {
			return werr
		}
		if rerr := os.Rename(tmp, dst); rerr != nil {
			_ = os.Remove(tmp)
			return rerr
		}
	}
	return nil
}

// replaceFileAtomically writes body to a temp file beside dst and
// renames it over dst (an interrupted process never strands a partial
// that later runs would treat as user-owned).
func replaceFileAtomically(dst string, body []byte) error {
	return noclobber.ReplaceFile(dst, body)
}

// compactionSeedMarker gates the one-time compaction.md seeding.
const compactionSeedMarker = ".compaction-seeded"

// CompactionPromptName is the editable summarizer prompt under
// config/prompts/. The engine loads it for the compaction summary only.
const CompactionPromptName = "compaction.md"

// seedCompactionPrompt publishes config/prompts/compaction.md once per home
// (create-if-absent, crash-atomic) and drops its marker so the operator's
// later edits and deletions are final.
func seedCompactionPrompt(ctx context.Context, paths Paths) error {
	prompts := paths.ConfigDir("prompts")
	if prompts == "" || markerExists(paths.Home, compactionSeedMarker) {
		return nil
	}
	if err := seedAsset(ctx, filepath.Join(prompts, CompactionPromptName), "seedassets/prompts/"+CompactionPromptName); err != nil {
		return err
	}
	return dropMarker(filepath.Join(paths.Home, compactionSeedMarker))
}

// methodSeedMarker gates the one-time method.md seeding.
const methodSeedMarker = ".method-seeded"

// seedMethodPrompt publishes config/prompts/method.md once per home (the
// working-method fragment every agent receives), create-if-absent and
// crash-atomic; its marker makes a later operator deletion final.
func seedMethodPrompt(ctx context.Context, paths Paths) error {
	prompts := paths.ConfigDir("prompts")
	if prompts == "" || markerExists(paths.Home, methodSeedMarker) {
		return nil
	}
	if err := seedAsset(ctx, filepath.Join(prompts, "method.md"), "seedassets/prompts/method.md"); err != nil {
		return err
	}
	return dropMarker(filepath.Join(paths.Home, methodSeedMarker))
}

// personaSeedMarker gates the one-time persona seeding (a later addition
// than the example roster; separate so pre-persona installs upgrade).
const personaSeedMarker = ".persona-seeded"

// personaSeedV2Marker gates the operator-persona re-seed (ward-v2).
const personaSeedV2Marker = ".persona-seeded-v2"

// personaV1Seeds embeds the ORIGINAL neutral persona bodies (pre-v2):
// the upgrade replaces them only when byte-identical (unmodified).
//
//go:embed seedassets/persona_v1/role.md seedassets/persona_v1/soul.md seedassets/persona_v1/os-linux.md
var personaV1FS embed.FS

var personaV1Bodies = map[string]string{
	"role.md":     mustReadSeed("seedassets/persona_v1/role.md"),
	"soul.md":     mustReadSeed("seedassets/persona_v1/soul.md"),
	"os-linux.md": mustReadSeed("seedassets/persona_v1/os-linux.md"),
}

func mustReadSeed(path string) string {
	raw, err := personaV1FS.ReadFile(path)
	if err != nil {
		panic("config: embedded v1 persona missing: " + err.Error())
	}
	return string(raw)
}

// seedAssetFSRead reads one embedded seed file's body.
func seedAssetFSRead(_ context.Context, path string) (string, error) {
	raw, err := seedFS.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("config: seed %s: %w", path, err)
	}
	return string(raw), nil
}

func markerExists(home, name string) bool {
	_, err := os.Stat(filepath.Join(home, name))
	return err == nil
}

// dropMarker writes a seed marker idempotently (concurrent writer is fine).
func dropMarker(marker string) error {
	mf, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return fmt.Errorf("config: seed marker %s: %w", marker, err)
	}
	return mf.Close()
}

// seedWalk walks one embed root into dstRoot, publishing each file
// crash-atomically (existing files untouched).
func seedWalk(ctx context.Context, srcRoot, dstRoot string) error {
	if dstRoot == "" {
		return nil // no destination wired (unit helpers)
	}
	return fs.WalkDir(seedFS, srcRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("config: walk seeds: %w", err)
		}
		if d.IsDir() {
			return nil
		}
		rel := filepath.ToSlash(p[len(srcRoot)+1:])
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("config: seed examples: %w", err)
		}
		return seedAsset(ctx, filepath.Join(dstRoot, filepath.FromSlash(rel)), p)
	})
}

// seedAsset publishes one embedded seed file at dest only when dest
// does not exist (see seedBytes for the crash-atomic publish).
func seedAsset(ctx context.Context, dest, src string) error {
	content, err := seedFS.ReadFile(src)
	if err != nil {
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	return seedBytes(ctx, dest, content)
}

// migrateLegacySkillsHooks relocates legacy config/{skills,hooks}/
// entries into the top-level roots (relocate-skills-hooks), one entry
// at a time: an entry whose destination exists is LEFT in place
// (never overwritten — the top-level copy stands); otherwise it moves
// up. Naturally idempotent: empty/absent legacy dirs are a no-op, and
// a hand-moved home (top-level populated, legacy empty) migrates
// nothing. Empty legacy directories are left in place (inert).
func migrateLegacySkillsHooks(paths Paths) error {
	pairs := []struct{ legacy, dest string }{
		{paths.ConfigDir("skills"), paths.SkillsDir},
		{paths.ConfigDir("hooks"), paths.HooksDir},
	}
	for _, p := range pairs {
		if p.legacy == "" || p.dest == "" || p.legacy == p.dest {
			continue
		}
		entries, err := os.ReadDir(p.legacy)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // absent legacy dir: nothing to migrate
			}
			return fmt.Errorf("config: migrate legacy %s: %w", p.legacy, err) // unreadable ≠ absent
		}
		if err := os.MkdirAll(p.dest, 0o755); err != nil {
			return fmt.Errorf("config: migrate %s: %w", p.dest, err)
		}
		for _, e := range entries {
			src := filepath.Join(p.legacy, e.Name())
			dst := filepath.Join(p.dest, e.Name())
			// No-clobber move: a destination that appears between the
			// listing and the move is a conflict, never an overwrite
			// (phase-1 gate finding — the registry's noclobber, shared).
			if err := noclobber.Move(src, dst); err != nil {
				if noclobber.IsExist(err) {
					continue // destination exists: never overwrite, legacy copy stays inert
				}
				return fmt.Errorf("config: migrate %s -> %s: %w", src, dst, err)
			}
		}
	}
	return nil
}
