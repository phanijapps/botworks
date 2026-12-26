package registry

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"crypto/sha256"
	"encoding/hex"
	"gopkg.in/yaml.v3"
)

// SkillSpec is a skill directory (Agent Skills layout) loaded from
// <skills-root>/<name>/SKILL.md (top-level ~/.zbot/skills) with
// optional bundled files.
type SkillSpec struct {
	Name        string
	Description string
	// Body is the SKILL.md content after the frontmatter — what runtime
	// provisioning inlines into the <skills> section (intent middleware).
	Body string
	Path string // the skill directory
	// ContentHash is the SHA-256 of the SKILL.md's bytes, in hex — the
	// same bytes the index hashes for the chat's rows (S2b). A picker
	// shows it and sends it back with a pick, so a substitution between
	// what the person saw and what the chat resolves is a refusal.
	ContentHash string
	Shared      bool // externally owned, read-only
	// Origin is derived at load: `marketplace`/`import` when a valid
	// .karta/provenance.yaml sidecar exists, `local` otherwise (local
	// is also the degradation for a malformed sidecar). Source is the
	// recorded owner/repo and Ref the recorded branch for marketplace
	// skills.
	Origin string
	Source string
	Ref    string
	// DisableModelInvocation is the Agent Skills flag: the skill is the
	// person's alone and is never offered to the model (34).
	DisableModelInvocation bool
}

// ParseSkillMD parses one SKILL.md with the loader's EXACT rules
// (frontmatter name+description required, strict decode with the path
// sink). Preview and install share it so the registry can never drop
// a previewed skill.
func ParseSkillMD(raw string) (name, description, body string, err error) {
	fmRaw, body, ok := splitFrontmatter(raw)
	if !ok {
		return "", "", "", fmt.Errorf("no YAML frontmatter")
	}
	var fmSpec skillFrontmatter
	if err := decodeFrontmatter(fmRaw, &fmSpec); err != nil {
		return "", "", "", fmt.Errorf("frontmatter decode: %w", err)
	}
	if fmSpec.Name == "" || fmSpec.Description == "" {
		return "", "", "", fmt.Errorf("frontmatter requires name and description")
	}
	return fmSpec.Name, fmSpec.Description, body, nil
}

// skillFrontmatter is the decoded SKILL.md frontmatter. The sink
// fields (Path, License, Metadata, AllowedTools) keep strict decoding
// tolerant of PACKAGING keys common in hand-moved/marketplace skills —
// they are decoded and ignored. Everything else unknown still errors.
type skillFrontmatter struct {
	Name         string `yaml:"name"`
	Description  string `yaml:"description"`
	Path         string `yaml:"path"`          // sink: decoded but never trusted
	License      string `yaml:"license"`       // sink: packaging key, ignored
	Metadata     any    `yaml:"metadata"`      // sink: packaging key, ignored
	AllowedTools any    `yaml:"allowed-tools"` // sink: packaging key, ignored
	// DisableModelInvocation keeps the skill person-only (the Agent Skills
	// format's flag; honored since 34).
	DisableModelInvocation *bool     `yaml:"disable-model-invocation"`
	Compatibility          yaml.Node `yaml:"compatibility"` // the Agent Skills packaging key (any shape), ignored
}

// SkillIsPersonOnly reports whether a SKILL.md asks to stay out of the
// model's context.
func SkillIsPersonOnly(raw string) bool {
	fmRaw, _, ok := splitFrontmatter(raw)
	if !ok {
		return false
	}
	var fm skillFrontmatter
	if decodeFrontmatter(fmRaw, &fm) != nil {
		return false
	}
	return fm.DisableModelInvocation != nil && *fm.DisableModelInvocation
}

// loadSkills loads <skills-root>/<name>/SKILL.md directories (the
// top-level ~/.zbot/skills since relocate-skills-hooks). SKILL.md
// must carry Agent Skills frontmatter (name, description); directories
// without a SKILL.md are skipped (they may hold bundled assets).
func loadSkills(snap *Snapshot, dir string, errs *[]LoadError, sharedRoot string, shared bool) {
	for _, e := range readKindDir(dir, KindSkill, errs) {
		if skipEntry(e.Name()) {
			continue
		}
		if !e.IsDir() {
			// a symlinked skill directory is a skill (34, as the index sees it)
			if info, serr := os.Stat(filepath.Join(dir, e.Name())); serr != nil || !info.IsDir() {
				continue
			}
		}
		skillDir := filepath.Join(dir, e.Name())
		skillMD := filepath.Join(skillDir, "SKILL.md")
		// Aliases into the external library are discovered only through its
		// own root, so disabling it removes them and precedence stays intact.
		if !shared && (SharedSkillPath(sharedRoot, skillDir) || SharedSkillPath(sharedRoot, skillMD)) {
			continue
		}
		isShared := shared
		var raw []byte
		var err error
		if isShared {
			raw, err = readSharedSkillManifest(skillMD)
		} else {
			raw, err = os.ReadFile(skillMD)
		}
		if err != nil {
			if os.IsNotExist(err) {
				continue // no SKILL.md: not a skill (assets-only directory)
			}
			addErr(errs, skillMD, KindSkill, err)
			continue
		}
		var spec SkillSpec
		_, _, ok := splitFrontmatter(string(raw))
		if !ok {
			addErr(errs, skillMD, KindSkill, fmt.Errorf("no YAML frontmatter"))
			continue
		}
		// Decode via the shared loader-exact parser (path sink inside).
		fmName, fmDesc, _, perr := ParseSkillMD(string(raw))
		if perr != nil {
			addErr(errs, skillMD, KindSkill, perr)
			continue
		}
		if len(snap.Skills) >= skillCapacity {
			addErr(errs, skillMD, KindSkill, fmt.Errorf("skill capacity %d exceeded; file overflows the managed list (sorted order decides the losers)", skillCapacity))
			continue
		}
		spec.Name = fmName
		spec.Description = fmDesc
		sum := sha256.Sum256(raw)
		spec.ContentHash = hex.EncodeToString(sum[:])
		_, _, spec.Body, _ = ParseSkillMD(string(raw)) //nolint:errcheck // perr already checked above on the same raw
		spec.Path = skillDir
		spec.Shared = isShared
		spec.DisableModelInvocation = SkillIsPersonOnly(string(raw))
		if isShared {
			spec.Origin = OriginLocal
		} else {
			applyProvenance(&spec, skillDir)
		}
		if existing, dup := snap.Skills[spec.Name]; dup {
			addErr(errs, skillMD, KindSkill, fmt.Errorf("duplicate skill name %q (keeping %s)", spec.Name, existing.Path))
			continue
		}
		snap.Skills[spec.Name] = spec
	}
}

// readSharedSkillManifest bounds external reads before parsing or indexing.
func readSharedSkillManifest(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("shared skill manifest must be a regular file")
	}
	const limit = skillBodyLimit + 16*1024
	if info.Size() > limit {
		return nil, fmt.Errorf("shared skill manifest exceeds %d bytes", limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, fmt.Errorf("shared skill manifest exceeds %d bytes", limit)
	}
	return raw, nil
}
