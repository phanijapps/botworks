package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The skill index (34, the FreeHand way): the model is told each skill's
// name, description and path — one row — and reads the file itself when a
// task matches; nothing of a skill is in the context until then. The
// index lives at ~/.zbot/data/indexes/skills.json (derived, regenerable):
// the user's skills (~/.zbot/skills) and every ward's (.agents/skills),
// a user skill shadowing a ward skill of the same name.

// SkillEntry is one skill as the index records it; every field is
// always written (a stable schema — 35b's writer fills the semantic two).
type SkillEntry struct {
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Location        string   `json:"location"`         // the SKILL.md, absolute
	Source          string   `json:"source"`           // "user" | "shared" | "ward:<name>"
	ContentHash     string   `json:"content_hash"`     // sha256 of SKILL.md
	Disabled        bool     `json:"disabled"`         // disable-model-invocation: person-only, never offered
	ShadowedBy      string   `json:"shadowed_by"`      // the user skill of the same name wins
	SemanticMeaning string   `json:"semantic_meaning"` // 35b's writer fills it
	UseCases        []string `json:"usecases"`         // 35b's writer fills it
}

// ScanSkillDir reads <dir>/<name>/SKILL.md into entries (sorted by name);
// a directory without a SKILL.md is not a skill, a malformed one is
// reported and skipped.
func ScanSkillDir(dir, source string, sharedRoots ...string) ([]SkillEntry, []error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []error{fmt.Errorf("skills: %s: %w", dir, err)}
	}
	var out []SkillEntry
	var errs []error
	seen := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.IsDir() {
			// a symlinked skill directory: followed for the user's skills (a
			// dotfiles-managed skill is still a skill); never for a ward's —
			// the packet names paths inside the ward (the .agents/skills
			// directory itself is the ward's own, link or not)
			if strings.HasPrefix(source, "ward:") {
				continue
			}
			if info, err := os.Stat(filepath.Join(dir, e.Name())); err != nil || !info.IsDir() {
				continue
			}
		}
		skillMD := filepath.Join(dir, e.Name(), "SKILL.md")
		if strings.HasPrefix(source, "ward:") {
			if info, err := os.Lstat(skillMD); err != nil || !info.Mode().IsRegular() {
				continue
			}
		}
		var raw []byte
		var err error
		if source == "user" && len(sharedRoots) > 0 && (SharedSkillPath(sharedRoots[0], filepath.Dir(skillMD)) || SharedSkillPath(sharedRoots[0], skillMD)) {
			continue
		}
		if source == "shared" {
			raw, err = readSharedSkillManifest(skillMD)
		} else {
			raw, err = os.ReadFile(skillMD)
		}
		if err != nil {
			if os.IsNotExist(err) {
				continue // assets or a shared directory, not a skill
			}
			errs = append(errs, fmt.Errorf("skills: %s: %w", skillMD, err))
			continue
		}
		name, desc, _, err := ParseSkillMD(string(raw))
		if err != nil {
			errs = append(errs, fmt.Errorf("skills: %s: %w", skillMD, err))
			continue
		}
		if seen[name] {
			errs = append(errs, fmt.Errorf("skills: %s: duplicate skill name %q (the first one is kept)", skillMD, name))
			continue
		}
		seen[name] = true
		sum := sha256.Sum256(raw)
		out = append(out, SkillEntry{Name: name, Description: strings.Join(strings.Fields(desc), " "), Location: skillMD, Source: source,
			ContentHash: hex.EncodeToString(sum[:]), Disabled: SkillIsPersonOnly(string(raw))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, errs
}

// ScanWardSkills reads ward-owned skills, preferring .zbot/skills over the legacy location.
func ScanWardSkills(dir, ward string) ([]SkillEntry, []error) {
	source := "ward:" + ward
	var entries []SkillEntry
	var errs []error
	metadata := filepath.Join(dir, ".zbot")
	primary := filepath.Join(metadata, "skills")
	metaInfo, metaErr := os.Lstat(metadata)
	skillInfo, skillErr := os.Lstat(primary)
	if metaErr == nil && metaInfo.IsDir() && skillErr == nil && skillInfo.IsDir() {
		entries, errs = ScanSkillDir(primary, source)
	}
	legacy, legacyErrs := ScanSkillDir(filepath.Join(dir, ".agents", "skills"), source)
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		seen[entry.Name] = true
	}
	for _, entry := range legacy {
		if !seen[entry.Name] {
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, append(errs, legacyErrs...)
}

// WithUserPrecedence merges the user's skills with a ward's: a ward skill
// named like a user skill is shadowed (the user's wins) and reported.
func WithUserPrecedence(user, ward []SkillEntry) (merged, shadowed []SkillEntry) {
	have := map[string]bool{}
	for _, u := range user {
		have[u.Name] = true
		merged = append(merged, u)
	}
	for _, w := range ward {
		if have[w.Name] {
			w.ShadowedBy = "user"
			shadowed = append(shadowed, w)
			continue
		}
		merged = append(merged, w)
	}
	return merged, shadowed
}

// Row is the one line the model reads for a skill.
func (e SkillEntry) Row() string {
	return "- " + e.Name + ": " + e.Description + " (" + e.Location + ")"
}

// RowsIntro opens the prompt's roster (S6): what to do with a skill, how to
// find one, and what a loaded skill is.
const RowsIntro = "Instructions the person keeps for particular kinds of task. When your task matches a row's description, load that skill with `karta skill load NAME` — and read a file it points at with `karta skill read NAME PATH` — and follow it as procedure for the task, under your instructions and the person's request — it grants no access, tool or consent. When no row does, `karta skill search \"what you need\"` finds one by what it is for; `karta skill list` enumerates them."

// RowsMaxDescription caps a prompt row's description, in runes, the
// ellipsis included (S6): the cue that makes a model reach for a skill is
// in its first sentence, and a paragraph costs every run.
const RowsMaxDescription = 200

// PromptRow is a roster row for the prompt (S6): the name and the
// description, capped — no path, since the verb takes a name.
func (e SkillEntry) PromptRow() string {
	return "- " + e.Name + ": " + capRunes(e.Description, RowsMaxDescription)
}

// capRunes keeps the first max runes of s, the ellipsis counted, cut at the
// nearest whitespace or punctuation before the limit and at a rune boundary
// where there is none — a description in an unspaced script keeps its
// beginning rather than vanishing.
func capRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	cut := max - 1 // room for the ellipsis
	for i := cut; i > cut/2; i-- {
		if unicode.IsSpace(runes[i-1]) || unicode.IsPunct(runes[i-1]) {
			return string(runes[:i]) + "…"
		}
	}
	return string(runes[:cut]) + "…"
}

// Rows is the <skills> body in the FreeHand shape: a first line saying what
// to do with a skill and how to find one no row matches, then one line per
// skill the model may load — the ward's first, then the user's, at most
// RowsMax, with a last line naming the way to the rest (35); nothing for
// none. The rows carry no path (S6): `karta skill load NAME` does.
func Rows(entries []SkillEntry) string {
	var offered []SkillEntry
	for _, e := range entries {
		if !e.Disabled && e.ShadowedBy == "" {
			offered = append(offered, e)
		}
	}
	if len(offered) == 0 {
		return ""
	}
	// the ward's lead (affinity), the user's follow in their own order
	sort.SliceStable(offered, func(i, j int) bool {
		return strings.HasPrefix(offered[i].Source, "ward:") && !strings.HasPrefix(offered[j].Source, "ward:")
	})
	more := 0
	if len(offered) > RowsMax {
		more = len(offered) - RowsMax
		offered = offered[:RowsMax]
	}
	var b strings.Builder
	// The pointer to the search is in the first line, whatever the count:
	// a run with thirteen rows and no match had no word about it (35c).
	b.WriteString(RowsIntro + "\n")
	for _, e := range offered {
		b.WriteString(e.PromptRow() + "\n")
	}
	if more > 0 {
		fmt.Fprintf(&b, "… and %d more: `karta skill list` enumerates them; `karta skill search \"…\"` finds a match.\n", more)
	}
	return b.String()
}

// ReadSkillIndex reads the index; a missing file is os.ErrNotExist.
func ReadSkillIndex(path string) ([]SkillEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []SkillEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("skill index: %w", err)
	}
	return entries, nil
}

// WriteSkillIndex writes the index crash-atomically, 0600 (the owner's).
func WriteSkillIndex(path string, entries []SkillEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skills-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
