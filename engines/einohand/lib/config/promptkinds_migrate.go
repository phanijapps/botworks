package config

// The kind migrations that carry a home's research.yaml forward (31's
// one-engine carry lives in promptkinds.go; these join it): the retired
// inputs leave (38b), the MCP section joins (36) — each content-matched
// and crash-atomic, a marked home too.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"zbot/engine/einohand/lib/sysprompt"
)

// mcpTail is the research kind's shipped dynamic tail (27–35, after 38b
// dropped the analyst's two inputs), its last section lines. A home whose
// file ends with them and names no `mcp` line gains one (36); a file the
// owner shaped differently is never written — the owner adds the line.
var mcpTail = []string{"- context: $recall", "- skills: $skills"}

// migrateMCPSection carries a home's research kind to 36's: `- mcp: $mcp`
// after the last section line, once.
func migrateMCPSection(kinds string) error {
	path := filepath.Join(kinds, sysprompt.KindResearch+".yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil // absent: seeded below
	}
	out, changed := mcpSectionLines(string(raw))
	if !changed {
		return nil
	}
	return rewriteKindFile(path, out)
}

// mcpSectionLines is the line-wise carry; it reports whether anything moved.
func mcpSectionLines(raw string) (string, bool) {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	tail := make([]string, 0, len(mcpTail))
	last := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if k, _, ok := strings.Cut(strings.TrimPrefix(t, "- "), ":"); ok && strings.TrimSuffix(k, "!") == "mcp" {
			return raw, false // already there, wherever the owner put it
		}
		last = i
		tail = append(tail, t)
		if len(tail) > len(mcpTail) {
			tail = tail[1:]
		}
	}
	if len(tail) != len(mcpTail) {
		return raw, false
	}
	for i := range mcpTail {
		if tail[i] != mcpTail[i] {
			return raw, false
		}
	}
	return strings.Join(insert(lines, last+1, "- mcp: $mcp"), "\n") + "\n", true
}

// retiredInputLines are the research kind's lines for the analyst's
// inputs (38b): `task_analysis` and `ward_step` name inputs the daemon
// no longer fills.
var retiredInputLines = map[string]bool{"- task_analysis: $task_analysis": true, "- ward_step: $ward_step": true}

// migrateRetiredInputs removes those lines from a home's research kind,
// once; comments and mode are kept, nothing else moves.
func migrateRetiredInputs(kinds string) error {
	path := filepath.Join(kinds, sysprompt.KindResearch+".yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil // absent: seeded below
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if retiredInputLines[strings.TrimSpace(l)] {
			continue
		}
		out = append(out, l)
	}
	if len(out) == len(lines) {
		return nil
	}
	return rewriteKindFile(path, strings.Join(out, "\n")+"\n")
}

// engineClause is the shipped header's engine sentence (27–30), dropped by
// the carry: the key form it describes no longer parses.
const engineClause = "; " + string(rune(96)) + "engine.key:" + string(rune(96)) + " only when that engine runs"

// oneEngineLines is the line-wise carry; it reports whether anything moved.
// Pass one moves lines (and drops the shipped header's engine clause); a
// key lands once — when two lines would share a key (eino's protocol
// beside the hand's, a pre-20 ward step beside the prefixed one) the
// engine's own wins. Pass two — the research kind only — puts the
// engine's protocol and the budget back when the shipped eino ones were
// the only ones: the protocol after the last static section before the
// first dynamic one (a run of comments kept above it), the budget after
// the protocol — or after a protocol the owner kept, wherever it sits.
func oneEngineLines(kind, raw string) (string, bool) {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	out := make([]string, 0, len(lines)+2)
	changed := false
	keyAt := func(key string) int { // the line already carrying the key, or -1
		for i, o := range out {
			if k, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(o), "- "), ":"); ok && strings.TrimSuffix(k, "!") == key {
				return i
			}
		}
		return -1
	}
	put := func(key, line string, wins bool) {
		if at := keyAt(key); at >= 0 {
			if !wins {
				return // the key is taken: this line goes
			}
			out[at] = line // the engine's own line replaces the other
			return
		}
		out = append(out, line)
	}
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.Contains(t, engineClause) {
			replaced := strings.Replace(t, engineClause, "", 1)
			changed = changed || replaced != t
			out = append(out, replaced)
			continue
		}
		if !strings.HasPrefix(t, "- eino.") && !strings.HasPrefix(t, "- einohand.") && t != "- protocol: research-protocol.md" {
			k, _, _ := strings.Cut(strings.TrimPrefix(t, "- "), ":")
			put(strings.TrimSuffix(k, "!"), l, false) // an owner's line: kept unless its key is already spoken for
			continue
		}
		changed = true
		key, value, _ := strings.Cut(strings.TrimPrefix(t, "- "), ": ")
		switch {
		case key == "eino.tools", key == "eino.roster", key == "eino.ward_step", key == "protocol", key == "eino.protocol" && value == "research-protocol.md":
			// gone with the engine (its shipped protocol comes back as the engine's own, below)
		case key == "einohand.ward_step":
			put("ward_step", "- ward_step: $ward_step", true)
		case key == "einohand.protocol":
			put("protocol", "- protocol: "+value, true)
		case key == "eino.protocol":
			put("protocol", "- protocol: "+value, false)
		case key == "einohand.budget":
			put("budget", "- budget: "+value, true)
		default:
			out = append(out, l) // an unknown engine prefix: left for the parser to refuse by name
		}
	}
	if !changed {
		return raw, false
	}
	if kind != sysprompt.KindResearch {
		return strings.Join(out, "\n") + "\n", true
	}
	at := keyAt("protocol")
	if at < 0 {
		out = insert(out, staticEnd(out), "- protocol: "+HandResearchPromptName)
		at = staticEnd(out) - 1
	}
	if keyAt("budget") < 0 {
		out = insert(out, at+1, "- budget: $budget")
	}
	return strings.Join(out, "\n") + "\n", true
}

// staticEnd is where the static sections end: after the last `- file`
// line before the first `- $input` line, keeping the comments that sit
// right above that boundary above it; with no dynamic section, the end.
func staticEnd(out []string) int {
	firstDynamic := -1
	for i, o := range out {
		if strings.HasPrefix(strings.TrimSpace(o), "- ") && strings.Contains(o, ": $") {
			firstDynamic = i
			break
		}
	}
	if firstDynamic < 0 {
		return len(out)
	}
	at := firstDynamic
	for at > 0 && strings.HasPrefix(strings.TrimSpace(out[at-1]), "#") {
		at--
	}
	return at
}

func insert(lines []string, at int, line string) []string {
	lines = append(lines, "")
	copy(lines[at+1:], lines[at:])
	lines[at] = line
	return lines
}

// osSectionFor resolves the retired os mode to a section file ("" = none);
// an unknown mode is an error, as the retired validation made it.
func osSectionFor(mode, goos string) (string, error) {
	switch mode {
	case "", "auto":
		if goos == "linux" || goos == "windows" || goos == "darwin" {
			return "os-" + goos, nil
		}
		return "", nil
	case "none":
		return "", nil
	case "linux", "windows", "darwin":
		return "os-" + mode, nil
	}
	return "", fmt.Errorf("os must be auto, none, linux, windows, or darwin (got %q)", mode)
}

func file(name, fallback string) string {
	if name == "" {
		name = fallback
	}
	return strings.TrimSuffix(name, ".md") + ".md"
}

func stem(name string) string {
	return strings.TrimSuffix(name, ".md")
}

// seedBytes publishes content at dest only when dest does not exist:
// content is written to a temporary dotfile in the destination directory
// and published with os.Link (link(2) never replaces an existing file), so
// an interrupted process can never strand a partial destination that later
// runs would treat as user-owned.
func seedBytes(ctx context.Context, dest string, content []byte) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".seed-*.tmp")
	if err != nil {
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	tmpName := tmp.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	if err := os.Link(tmpName, dest); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil // user-owned after first write — never overwrite
		}
		return fmt.Errorf("config: seed %s: %w", dest, err)
	}
	published = true
	_ = os.Remove(tmpName) // the content lives at dest now
	return nil
}
