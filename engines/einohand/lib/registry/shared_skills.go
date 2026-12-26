package registry

import (
	"os"
	"path/filepath"
	"strings"
)

// SharedSkillSource returns the configured external root and whether discovery is enabled.
func (r *Registry) SharedSkillSource() (string, bool) {
	dirs := r.dirsPtr.Load()
	if dirs == nil {
		return "", false
	}
	return dirs.SharedSkills, dirs.SharedSkillsEnabled
}

// EnableSharedSkills publishes a fresh skill inventory under the registry mutation lock.
func (r *Registry) EnableSharedSkills(enabled bool) {
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	dirs := r.dirsPtr.Load()
	if dirs == nil {
		return
	}
	next := *dirs
	next.SharedSkillsEnabled = enabled
	r.dirsPtr.Store(&next)
	if r.watchShared != nil {
		r.watchShared(enabled)
	}
	r.reloadKindLocked(KindSkill)
}

// RefreshSharedSkills also handles edits through symlinked user skill directories.
func (r *Registry) RefreshSharedSkills() {
	if _, enabled := r.SharedSkillSource(); !enabled {
		return
	}
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	r.reloadKindLocked(KindSkill)
}

func (r *Registry) sharedSkillProtected(skill SkillSpec) bool {
	root, _ := r.SharedSkillSource()
	return skill.Shared || SharedSkillPath(root, skill.Path) || SharedSkillPath(root, filepath.Join(skill.Path, "SKILL.md"))
}

// SharedSkillPath recognizes the root and targets of shared directory or
// manifest symlinks, including when a managed path aliases the same package.
func SharedSkillPath(root, path string) bool {
	if root == "" {
		return false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	within := func(candidate string) bool {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return false
		}
		relative, err := filepath.Rel(resolved, target)
		return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
	}
	if within(root) {
		return true
	}
	children, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, child := range children {
		dir := filepath.Join(root, child.Name())
		if within(dir) || within(filepath.Join(dir, "SKILL.md")) {
			return true
		}
	}
	return false
}

// WithSharedFallback appends shared skills whose names are not occupied by
// explicitly managed or ward-owned skills. The earlier source wins.
func WithSharedFallback(existing, shared []SkillEntry) (merged, shadowed []SkillEntry) {
	merged = append([]SkillEntry(nil), existing...)
	names := make(map[string]string, len(existing))
	for _, entry := range existing {
		names[entry.Name] = entry.Source
	}
	for _, entry := range shared {
		if source, found := names[entry.Name]; found {
			entry.ShadowedBy = source
			shadowed = append(shadowed, entry)
			continue
		}
		merged = append(merged, entry)
	}
	return merged, shadowed
}
