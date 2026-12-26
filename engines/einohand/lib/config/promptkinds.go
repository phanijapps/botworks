package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"zbot/engine/einohand/lib/sysprompt"
)

// Prompt kinds (27): one YAML array per prompt kind under
// config/prompts/kinds/, write-once under .prompt-kinds-seeded (the two
// kinds; the analyst's kind and plan protocol left in 38d). A home that still carries
// the retired `system_prompt:` key gets that selection translated into
// the two kinds before they are written — once; afterwards the key is
// ignored (boot says so).

// promptKindsSeedMarker gates the one-time kinds seeding.
const promptKindsSeedMarker = ".prompt-kinds-seeded"

// PromptKindsDirName is the kinds directory under config/prompts/.
const PromptKindsDirName = sysprompt.KindDirName

// HandResearchPromptName is the one engine's research guidance (28): wards
// are optional, the three verbs, the four-entry layout, work by script.
const HandResearchPromptName = "hand-research.md"

// handResearchBody is that guidance, seeded once.
const handResearchBody = "# Research\n\n" +
	"A ward is for work worth keeping — a domain you will return to. A\n" +
	"one-off answer needs none: work in the run directory and say so.\n\n" +
	"For a durable topic: `karta ward list`. An existing ward fits → `karta ward use NAME`.\n" +
	"None fits → `karta ward create NAME --json '{\"archetype\":\"research\"}'` with a reusable\n" +
	"domain name (kebab-case: " +
	"`market-research`, not `amd-q3-earnings`). Enter it before you write.\n\n" +
	"A research ward is four things: `AGENTS.md` (what belongs where — keep\n" +
	"it current), `src/` (sources, copied verbatim), `wiki/` (the deliverable,\n" +
	"linked pages), `.attachments/` (images and files the pages embed).\n" +
	"Append what you did to `AGENTS.md`.\n\n" +
	"Do the work by script. One command that reads, transforms and writes,\n" +
	"printing a summary — never a file at a time; never a document in the\n" +
	"output. Check your work with a script too (links resolve, counts match).\n"

// handResearchSeedMarker gates the one-time seeding of hand-research.md.
const handResearchSeedMarker = ".hand-research-seeded"

// seedHandResearch publishes config/prompts/hand-research.md once per home
// (create-if-absent), whatever marked the kinds before.
func seedHandResearch(ctx context.Context, paths Paths, prompts string) error {
	if prompts == "" || markerExists(paths.Home, handResearchSeedMarker) {
		return nil
	}
	if err := seedBytes(ctx, filepath.Join(prompts, HandResearchPromptName), []byte(handResearchBody)); err != nil {
		return err
	}
	return dropMarker(filepath.Join(paths.Home, handResearchSeedMarker))
}

const kindsHeader = `# Each line is one section, top to bottom: ` + "`key: file`" + ` renders <key>…</key> with the body of
# config/prompts/<file>.md; ` + "`key: $input`" + ` renders a section the daemon fills at request time (empty → no
# section); ` + "`key!`" + ` must resolve or the run fails.
# Delete a line to drop the section. Edits apply to the next request.`

// shippedSelection is the selection the kinds are seeded with: the
// retired key's shipped values (Default no longer writes the key).
var shippedSelection = SystemPromptConfig{Role: "role", Soul: "soul", OS: "auto", Tools: "tools", Custom: []string{"research-protocol"}} // the pre-27 shipped shape: SystemPromptIsDefault compares against it; the seeding ignores Tools and research-protocol

// SystemPromptIsDefault reports whether the retired system_prompt key is
// absent or carries the shipped selection: such a home seeds the kinds as
// shipped and hears nothing at boot.
func (c Config) SystemPromptIsDefault() bool {
	return sameSelection(c.SystemPrompt, SystemPromptConfig{}) || sameSelection(c.SystemPrompt, shippedSelection)
}

// sameSelection compares two retired selections field by field (the struct
// carries a slice, so == does not apply).
func sameSelection(a, b SystemPromptConfig) bool {
	return a.Role == b.Role && a.Soul == b.Soul && a.OS == b.OS && a.Tools == b.Tools && slices.Equal(a.Custom, b.Custom)
}

// seedPromptKinds publishes the two kinds once per home
// (create-if-absent, crash-atomic), translating a non-default retired
// system_prompt selection into them first.
func seedPromptKinds(ctx context.Context, paths Paths, sp SystemPromptConfig) error {
	prompts := paths.ConfigDir("prompts")
	if prompts == "" {
		return nil
	}
	if err := migrateOneEngine(sysprompt.KindsDir(prompts)); err != nil {
		return err
	}
	// 38b: the analyst's two inputs leave a research kind that lists them
	// first — then 36: the MCP section joins a kind that carries the
	// shipped dynamic tail (a marked home too)
	if err := migrateRetiredInputs(sysprompt.KindsDir(prompts)); err != nil {
		return err
	}
	if err := migrateMCPSection(sysprompt.KindsDir(prompts)); err != nil {
		return err
	}
	// 28: the one engine's research guidance seeds under its own marker, on
	// every kind of home (a home marked by 27 never sees the loop below)
	if err := seedHandResearch(ctx, paths, prompts); err != nil {
		return err
	}
	if markerExists(paths.Home, promptKindsSeedMarker) {
		return nil
	}
	quick, research, err := seededKinds(sp, runtime.GOOS)
	if err != nil {
		return fmt.Errorf("config: %s: system_prompt: %w", paths.ConfigFile, err)
	}
	// both translated kinds must parse before anything is written: a
	// selection that cannot translate leaves no hybrid home behind
	for name, body := range map[string][]byte{sysprompt.KindQuickChat: quick, sysprompt.KindResearch: research} {
		if _, err := sysprompt.ParseKind(name, body); err != nil {
			return fmt.Errorf("config: %s: system_prompt: %w", paths.ConfigFile, err)
		}
	}
	kinds := sysprompt.KindsDir(prompts)
	for file, body := range map[string][]byte{
		filepath.Join(kinds, "quick_chat.yaml"):        quick,
		filepath.Join(kinds, "research.yaml"):          research,
		filepath.Join(prompts, HandResearchPromptName): []byte(handResearchBody),
	} {
		if err := seedBytes(ctx, file, body); err != nil {
			return err
		}
	}
	return dropMarker(filepath.Join(paths.Home, promptKindsSeedMarker))
}

// seededKinds builds the two kinds: the shipped arrays for a default (or
// absent) selection; a non-default retired selection translated as role,
// soul, os, method, protocol, budget, then its custom files (minus eino's
// protocol) and the dynamic sections. (A 27 home with the same selection,
// carried by migrateOneEngine, keeps its custom lines where they were —
// before the method.)
func seededKinds(sp SystemPromptConfig, goos string) (quick, research []byte, err error) {
	if len(sp.Custom) == 0 && sp.Role == "" && sp.Soul == "" && sp.OS == "" && sp.Tools == "" {
		sp = shippedSelection // a home that never set the key
	}
	osName, err := osSectionFor(sp.OS, goos)
	if err != nil {
		return nil, nil, err
	}
	var q, r []string
	add := func(key, value string) { q = append(q, "- "+key+": "+value); r = append(r, "- "+key+": "+value) }
	add("role!", file(sp.Role, "role"))
	if sp.Soul != "" {
		add("soul", file(sp.Soul, "soul"))
	}
	if osName != "" {
		add("os", osName+".md")
	}
	q = append(q, "- method: method.md", "- context: $recall")
	r = append(r, "- method: method.md", // the working method, first of the static sections after the identity
		"- protocol: "+HandResearchPromptName, // the engine's own ward guidance and "work by script" (28; unprefixed, 31)
		"- budget: $budget")                   // the step budget, told
	for _, c := range sp.Custom {
		if stem(c) == "research-protocol" {
			continue // eino's protocol: the engine's own replaced it (28)
		}
		r = append(r, "- "+stem(c)+": "+file(c, c))
	}
	r = append(r, "- context: $recall", "- skills: $skills",
		"- mcp: $mcp") // the configured MCP servers, one line each (36)
	quick = []byte("# Quick Chat's system prompt.\n" + kindsHeader + "\n" + strings.Join(q, "\n") + "\n")
	research = []byte("# A root goal run's system prompt (agent-named runs get the $ sections alone).\n" + kindsHeader + "\n" + strings.Join(r, "\n") + "\n")
	return quick, research, nil
}

// migrateOneEngine (31) carries a home's kinds from the two-engine grammar
// to the one engine's. The eino-only lines go (typed tools, the roster,
// eino's ward step); the einohand-prefixed ones lose their prefix; eino's
// shipped protocol yields to the engine's own, the budget line beside it
// once; any other engine-prefixed key is left for the parser to refuse by
// name. A file without such a line is never written; a rewritten one keeps
// its mode, crash-atomically.
func migrateOneEngine(kinds string) error {
	for _, name := range []string{sysprompt.KindResearch, sysprompt.KindQuickChat, "intent_analysis"} { // the analyst's kind too: an old home's file may still carry engine prefixes (38d)
		path := filepath.Join(kinds, name+".yaml")
		if err := migrateOneEngineFile(name, path); err != nil {
			return err
		}
	}
	return nil
}

func migrateOneEngineFile(name, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil // absent: seeded below
	}
	out, changed := oneEngineLines(name, string(raw))
	if !changed {
		return nil
	}
	return rewriteKindFile(path, out)
}

// rewriteKindFile writes a carried kind crash-atomically, keeping its mode.
func rewriteKindFile(path, out string) error {
	info, err := os.Stat(path)
	if err != nil {
		return nil // vanished: nothing to carry
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".kind-carry-*.tmp")
	if err != nil {
		return fmt.Errorf("config: %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.WriteString(out); err != nil {
		tmp.Close()
		return fmt.Errorf("config: %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: %s: %w", path, err)
	}
	if err := os.Chmod(tmpName, info.Mode().Perm()); err != nil {
		return fmt.Errorf("config: %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: %s: %w", path, err)
	}
	return nil
}
