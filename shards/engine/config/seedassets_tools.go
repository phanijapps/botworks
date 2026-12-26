package config

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// toolsPromptPre15 is the tools.md every home seeded before 15: a hand-kept
// list of the tools (memory, knowledge, builtins) and a "Coming (not yet
// available)" paragraph. 15 renders the roster per exchange from the
// capabilities the pieces publish; an unedited copy is upgraded once under
// its marker (upgradeToolsPrompt), an edited one is the operator's to keep.
//
//go:embed seedassets/upgrades
var toolsPromptPreviousFS embed.FS

// toolsPromptPrevious holds every seeded body before 15 (the 2026-12-01
// body, then the shorter 2026-11-29 one), read once on first use; an
// embedded file that cannot be read yields no bodies — the upgrade then
// matches nothing and says so by leaving every copy alone.
var (
	toolsPromptPreviousOnce   sync.Once
	toolsPromptPreviousBodies []string
)

func toolsPromptPrevious() []string {
	toolsPromptPreviousOnce.Do(func() {
		for _, name := range []string{"tools-pre15.md", "tools-pre15-short.md"} {
			b, err := toolsPromptPreviousFS.ReadFile("seedassets/upgrades/" + name)
			if err != nil {
				toolsPromptPreviousBodies = nil
				return
			}
			toolsPromptPreviousBodies = append(toolsPromptPreviousBodies, string(b))
		}
	})
	return toolsPromptPreviousBodies
}

// toolsRosterSeedMarker gates the one-time tools.md upgrade of 15.
const toolsRosterSeedMarker = ".tools-roster-v15"

// retiredCapabilityHeadings maps the memory section's retired headings
// (a rename seam: the two retired names appear here and in the test, and
// nowhere else in the tree — rule 5.7 allows these two files for it)
// (the capability was renamed twice before it became Alaya) to the current
// one, so every seeded variant of a body compares equal without embedding
// the retired names anywhere in the tree.
var retiredCapabilityHeadings = regexp.MustCompile(`(?m)^## memory \((chitta|khosha)\)$`)

// normalizeToolsPrompt makes an installed tools.md comparable with the
// seeded bodies: the retired headings to the current one.
func normalizeToolsPrompt(body string) string {
	return retiredCapabilityHeadings.ReplaceAllString(body, "## memory (alaya)")
}

// isPreviousToolsPrompt reports whether an installed tools.md is one of the
// seeded bodies before 15 — unedited by the operator.
func isPreviousToolsPrompt(body string) bool {
	body = normalizeToolsPrompt(body)
	for _, prev := range toolsPromptPrevious() {
		if body == prev {
			return true
		}
	}
	return false
}

// upgradeToolsPrompt replaces config/prompts/tools.md with the current
// seed when the installed copy still is a seeded pre-15 body (user-edited
// copies are untouched), then places the marker. It runs on every bootstrap
// until the installed copy is neither: a home whose marker was placed by
// the first cut — whose match was narrower than the seeded variants —
// heals on its next start. Without it every upgraded home would tell the
// model its old hand-kept list and the "Coming" paragraph beside the
// rendered roster, twice and possibly contradicting.
func upgradeToolsPrompt(ctx context.Context, paths Paths) error {
	if paths.Home == "" {
		return nil // no destination wired (unit helpers)
	}
	marker := filepath.Join(paths.Home, toolsRosterSeedMarker)
	dst := filepath.Join(paths.ConfigDir("prompts"), "tools.md")
	raw, err := os.ReadFile(dst)
	if os.IsNotExist(err) {
		return dropMarker(marker) // absent (user deleted it): untouched
	}
	if err != nil {
		return err // unreadable ≠ absent: no marker, retry next bootstrap
	}
	if !isPreviousToolsPrompt(string(raw)) {
		return dropMarker(marker) // user-modified (or already current): untouched
	}
	newBody, rerr := seedAssetFSRead(ctx, "seedassets/prompts/tools.md")
	if rerr != nil {
		return rerr
	}
	if err := replaceFileAtomically(dst, []byte(newBody)); err != nil {
		return err
	}
	return dropMarker(marker)
}

// installedToolsPromptIsPrevious reports whether the installed tools.md is
// a seeded pre-15 body (cheap: one small read; unreadable counts as no).
func installedToolsPromptIsPrevious(paths Paths) bool {
	raw, err := os.ReadFile(filepath.Join(paths.ConfigDir("prompts"), "tools.md"))
	return err == nil && isPreviousToolsPrompt(string(raw))
}
