package boot

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/registry"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

// The skill index (34, the FreeHand way): ~/.zbot/data/indexes/skills.json
// lists every skill — the user's (~/.zbot/skills) and each ward's
// (.zbot/skills and legacy .agents/skills) — with name, description, location, source and content
// hash; a ward skill named like a user skill is shadowed and said so once
// at boot. A run's prompt lists the rows for the session (the user's and
// the session's active ward's), read fresh per run; the model reads a
// skill's file when a task matches. A ward's directory is reached through
// its host, never by building a path from the vault root.

// SkillIndexPath is the index file under the home.
func SkillIndexPath(home string) string { return filepath.Join(home, "data", "indexes", "skills.json") }

// writeSkillIndex scans the roots and writes the index; it reports the
// shadowed names for the boot log. Without a provider (or one without the
// locator seam) only the user's skills are indexed; a ward's directory
// comes from the locator — no ward is entered, nothing is stamped.
func writeSkillIndex(ctx context.Context, home string, provider domain.WardProvider, sharedRoots ...string) ([]string, error) {
	sharedRoot := config.SharedSkillDirectory()
	user, errs := registry.ScanSkillDir(filepath.Join(home, "skills"), "user", sharedRoot)
	for _, e := range errs {
		log.Printf("zbotd: skills: %v", e)
	}
	entries := user
	var shared []registry.SkillEntry
	if len(sharedRoots) > 0 {
		shared = scanSharedSkills(sharedRoots[0])
	}

	var shadowed []registry.SkillEntry
	if provider != nil {
		if locator, ok := provider.(domain.WardLocator); ok {
			if infos, err := provider.Vault().Index(ctx); err != nil {
				log.Printf("zbotd: skills: ward index: %v (ward skills not indexed)", err)
			} else {
				for _, info := range infos {
					dir, ok := locator.WardDir(info.Name)
					if !ok {
						continue
					}
					ward, werrs := registry.ScanWardSkills(dir, info.Name)
					for _, e := range werrs {
						log.Printf("zbotd: skills: %v", e)
					}
					// against the user's alone: two wards may keep one name
					merged, shadow := registry.WithUserPrecedence(user, ward)
					entries = append(entries, merged[len(user):]...)
					shadowed = append(shadowed, shadow...)
				}
			}
		}
	}
	global, sharedShadow := registry.WithSharedFallback(user, shared)
	entries = append(entries, global[len(user):]...)
	shadowed = append(shadowed, sharedShadow...)
	// the semantic fields (35b's writer) survive a rescan while a skill is
	// unchanged — the shadowed ones too; a broken previous index is said
	// once, not dropped in silence
	prev, perr := readSkillIndex(SkillIndexPath(home))
	switch {
	case perr == nil:
		entries = registry.CarrySemantic(prev, entries)
		shadowed = registry.CarrySemantic(prev, shadowed)
	case !os.IsNotExist(perr):
		log.Printf("zbotd: skills: previous index unreadable (the semantic fields start over): %v", perr)
	}
	if err := registry.WriteSkillIndex(SkillIndexPath(home), append(entries, shadowed...)); err != nil {
		return nil, fmt.Errorf("skill index: %w", err)
	}
	names := make([]string, 0, len(shadowed))
	for _, s := range shadowed {
		names = append(names, s.Name+" ("+s.Source+")")
	}
	return names, nil
}

// skillRowsFor is the wrapper's SkillRows: the session's rows, read fresh —
// the user's skills and the active ward's, the user's winning a collision.
// semantic (35b) is started by a run's rows when one of them lacks its
// meaning; nil or disabled is no writer.
func skillRowsFor(home string, kit *engineKit, semantic *registry.SemanticWriter, sharedRoots ...func() string) func(string) []registry.SkillEntry {
	userRoot := filepath.Join(home, "skills")
	sharedRoot := config.SharedSkillDirectory()
	// the index's semantic fields ride along on every path (35): search
	// ranks by them, in a ward or out of one
	overlay := func(rows []registry.SkillEntry) []registry.SkillEntry {
		if prev, err := readSkillIndex(SkillIndexPath(home)); err == nil {
			return registry.CarrySemantic(prev, rows)
		}
		return rows
	}
	return func(sessionID string) []registry.SkillEntry { // the kit's fields are read per run: the engine fills them after this is built
		user, errs := registry.ScanSkillDir(userRoot, "user", sharedRoot)
		for _, e := range errs {
			log.Printf("zbotd: skills: %v", e)
		}
		rows := user
		var view *domain.WardView
		if kit != nil && kit.activeWardView != nil {
			view = kit.activeWardView(sessionID)
		}
		if view != nil && view.Name != "" && view.Dir != "" {
			ward, werrs := registry.ScanWardSkills(view.Dir, view.Name)
			for _, e := range werrs {
				log.Printf("zbotd: skills: %v", e)
			}
			rows, _ = registry.WithUserPrecedence(user, ward)
		}
		if len(sharedRoots) > 0 {
			rows, _ = registry.WithSharedFallback(rows, scanSharedSkills(sharedRoots[0]()))
		}
		rows = overlay(rows)
		semantic.Ensure(rows) // background: nothing waits for it
		return rows
	}
}

// readSkillIndex reads the index file; a missing or broken file is no
// previous index.
func readSkillIndex(path string) ([]registry.SkillEntry, error) { return registry.ReadSkillIndex(path) }

func activeSharedSkillRoot(reg *registry.Registry) string {
	root, enabled := reg.SharedSkillSource()
	if enabled {
		return root
	}
	return ""
}

func scanSharedSkills(root string) []registry.SkillEntry {
	if root == "" {
		return nil
	}
	rows, errs := registry.ScanSkillDir(root, "shared")
	for _, err := range errs {
		log.Printf("zbotd: skills: %v", err)
	}
	return rows
}

// quickChatSkillTools use the chat service's own host, including wards entered
// during a tool round, rather than the research engine's session host map.
func quickChatSkillTools(home string, reg *registry.Registry, host domain.WardHost, sessionID string) []domain.Tool {
	kit := &engineKit{activeWardView: func(string) *domain.WardView {
		if host == nil {
			return nil
		}
		return host.Active()
	}}
	rows := skillRowsFor(home, kit, nil, func() string { return activeSharedSkillRoot(reg) })
	entries := func() []registry.SkillEntry { return rows(sessionID) }
	// A load reads under the root its source allows: the home's skills, the
	// shared root while the operator has it enabled, the entered ward's own
	// skills. An indexed path is not permission to read; the root is (S1).
	roots := skillRootsFor(home, reg, func() *domain.WardView {
		if host == nil {
			return nil
		}
		return host.Active() // asked at admission
	})
	return []domain.Tool{handskills.NewListTool(entries), handskills.NewSearchTool(entries), handskills.NewLoadTool(entries, roots), handskills.NewReadTool(entries, roots)}
}
