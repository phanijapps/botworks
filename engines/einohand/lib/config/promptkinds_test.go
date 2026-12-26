package config

import (
	"context"
	"os"
	"time"

	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"zbot/engine/einohand/lib/sysprompt"
)

// TestPromptKindsSeed (27): a fresh home seeds the two kinds, write-once
// (38d: no analyst kind, no plan protocol) — a later edit or deletion
// sticks; the seeded kinds load and validate.
// linesOf is a kind's section lines, comments and blanks aside.
func linesOf(raw string) []string {
	var out []string
	for _, l := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, t+"\n")
		}
	}
	return out
}

func kindsDir(paths Paths) string { return sysprompt.KindsDir(paths.ConfigDir("prompts")) }

func TestPromptKindsSeed(t *testing.T) {
	home := t.TempDir()
	paths := NewPaths(home)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	kinds := filepath.Join(paths.ConfigDir("prompts"), PromptKindsDirName)
	for _, f := range []string{"quick_chat.yaml", "research.yaml"} {
		if _, err := os.Stat(filepath.Join(kinds, f)); err != nil {
			t.Fatalf("kind %s not seeded: %v", f, err)
		}
	}
	if err := sysprompt.Validate(kinds); err != nil {
		t.Fatalf("seeded kinds do not validate: %v", err)
	}
	research, _ := os.ReadFile(filepath.Join(kinds, "research.yaml"))
	osName, _ := osSectionFor("auto", "linux")
	// 31: one engine — no eino lines, no engine prefixes; the engine's
	// protocol and the told budget after the method
	wantOrder := []string{"- role!: role.md\n", "- soul: soul.md\n", "- os: " + osName + ".md\n", "- method: method.md\n",
		"- protocol: " + HandResearchPromptName + "\n", "- budget: $budget\n", "- context: $recall\n",
		"- skills: $skills\n", "- mcp: $mcp\n"}
	if got := linesOf(string(research)); strings.Join(got, "|") != strings.Join(wantOrder, "|") {
		t.Fatalf("research.yaml = %q", got)
	}
	for _, no := range []string{"eino.", "einohand.", "tools.md"} {
		if strings.Contains(string(research), no) {
			t.Fatalf("research.yaml carries %q:\n%s", no, research)
		}
	}
	quickBytes, _ := os.ReadFile(filepath.Join(kinds, "quick_chat.yaml"))
	qWant := []string{"- role!: role.md\n", "- soul: soul.md\n", "- os: " + osName + ".md\n", "- method: method.md\n", "- context: $recall\n"}
	if got := linesOf(string(quickBytes)); strings.Join(got, "|") != strings.Join(qWant, "|") {
		t.Fatalf("quick_chat.yaml = %q", got)
	}
	for _, no := range []string{"protocol", "task_analysis", "roster", "budget"} {
		if strings.Contains(string(quickBytes), no) {
			t.Fatalf("quick_chat.yaml carries %q:\n%s", no, quickBytes)
		}
	}
	// write-once: with the marker present, an edit survives and a deletion
	// stays deleted (the marker is what makes deletions final)
	edited := filepath.Join(kinds, "soul.yaml")
	if err := os.WriteFile(edited, []byte("- role!: role.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rp := filepath.Join(kinds, "research.yaml")
	if err := os.WriteFile(rp, []byte("# mine\n- role!: role.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(kinds, "quick_chat.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(rp); string(again) != "# mine\n- role!: role.md\n" {
		t.Fatalf("an edited kind was overwritten:\n%s", again)
	}
	if _, err := os.Stat(filepath.Join(kinds, "quick_chat.yaml")); !os.IsNotExist(err) {
		t.Fatalf("a deleted kind resurrected (%v)", err)
	}
	// a first run that wrote the files but crashed before its marker: the
	// publish step itself must keep the edit (a deleted file is seeded
	// again — nothing recorded the deletion)
	if err := os.Remove(filepath.Join(home, promptKindsSeedMarker)); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(rp); string(again) != "# mine\n- role!: role.md\n" {
		t.Fatalf("without the marker an edited kind was overwritten:\n%s", again)
	}
	if _, err := os.Stat(filepath.Join(kinds, "quick_chat.yaml")); err != nil {
		t.Fatalf("without the marker a deleted kind is seeded again: %v", err)
	}
}

// TestRetiredSystemPromptKeyTranslated (27): a home whose config.yaml still
// carries a non-default system_prompt selection gets it translated into the
// two kinds once; afterwards the key is ignored and the selection is
// reported as non-default so boot can say so.
func TestRetiredSystemPromptKeyTranslated(t *testing.T) {
	home := t.TempDir()
	paths := NewPaths(home)
	if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgFile := paths.ConfigFile
	if err := Bootstrap(context.Background(), paths); err != nil { // writes the default config.yaml, seeds everything once
		t.Fatal(err)
	}
	// a pre-27 home: the kinds are removed and the marker reset, and the
	// retired key carries an operator's selection
	raw, err := os.ReadFile(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["system_prompt"]; ok {
		t.Fatalf("a fresh config.yaml must not carry the retired key:\n%s", raw)
	}
	// a pre-27 home carried it: put an operator's selection back
	doc["system_prompt"] = map[string]any{"role": "my-role", "soul": "", "os": "none", "tools": "", "custom": []string{"alpha", "beta"}}
	edited, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgFile, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	kinds := filepath.Join(paths.ConfigDir("prompts"), PromptKindsDirName)
	for _, f := range []string{"quick_chat.yaml", "research.yaml"} {
		_ = os.Remove(filepath.Join(kinds, f))
	}
	if err := os.Remove(filepath.Join(home, promptKindsSeedMarker)); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	research, _ := os.ReadFile(filepath.Join(kinds, "research.yaml"))
	for _, want := range []string{"- role!: my-role.md\n", "- method: method.md\n", "- protocol: " + HandResearchPromptName + "\n", "- alpha: alpha.md\n", "- beta: beta.md\n"} {
		if !strings.Contains(string(research), want) {
			t.Fatalf("translated research.yaml lacks %q:\n%s", want, research)
		}
	}
	for _, no := range []string{"- soul:", "- os:", "eino.", "einohand.", "research-protocol"} {
		if strings.Contains(string(research), no) {
			t.Fatalf("translated research.yaml must not carry %q:\n%s", no, research)
		}
	}
	quick, _ := os.ReadFile(filepath.Join(kinds, "quick_chat.yaml"))
	if strings.Contains(string(quick), "alpha") || strings.Contains(string(quick), "roster") || !strings.Contains(string(quick), "- role!: my-role.md") || !strings.Contains(string(quick), "- context: $recall") {
		t.Fatalf("translated quick_chat.yaml:\n%s", quick)
	}
	cfg, err := Load(paths)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SystemPromptIsDefault() {
		t.Fatal("a non-default retired selection must be reported as such")
	}
}

// TestRetiredSelectionIsTranslatedValidated (27, review P2-9): a retired
// selection that would translate into a kind the grammar rejects fails
// by name — before the marker drops — and an unknown os mode is an
// error, not a silently dropped section; an absent key is the default
// selection (no notice), and a fresh config.yaml no longer carries it.
func TestRetiredSelectionIsTranslatedValidated(t *testing.T) {
	for name, sp := range map[string]SystemPromptConfig{
		"odd stem":   {Role: "role", Custom: []string{"House Rules"}},
		"clash":      {Role: "role", Custom: []string{"method"}},
		"unknown os": {Role: "role", OS: "plan9"},
		"odd role":   {Role: "Role"},
		"input stem": {Role: "$role"},
	} {
		t.Run(name, func(t *testing.T) {
			paths := NewPaths(t.TempDir())
			if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
				t.Fatal(err)
			}
			err := seedPromptKinds(context.Background(), paths, sp)
			if err == nil || !strings.Contains(err.Error(), "system_prompt") {
				t.Fatalf("a retired selection that cannot translate must fail naming system_prompt: %v", err)
			}
			if markerExists(paths.Home, promptKindsSeedMarker) {
				t.Fatal("the marker must not drop on a failed translation")
			}
			// nothing is written on a failed translation: the next boot must
			// not find a hybrid home (a translated chat kind, a shipped research)
			if entries, err := os.ReadDir(sysprompt.KindsDir(paths.ConfigDir("prompts"))); err == nil && len(entries) != 0 {
				t.Fatalf("files written before the failure: %v", entries)
			}
		})
	}
	if !(Config{}).SystemPromptIsDefault() {
		t.Fatal("an absent key is the default selection")
	}
	raw, err := yaml.Marshal(Default())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "system_prompt") {
		t.Fatalf("a fresh config.yaml must not carry the retired key:\n%s", raw)
	}
}

// TestKindsMigrateToOneEngine (31): a home's kinds in the two-engine
// grammar — 28's shape, 27's, the pre-20 one, or an owner's selection with
// engine-prefixed lines — are carried line by line to the one engine's:
// eino's lines go, the einohand-prefixed ones lose their prefix, eino's
// shipped protocol yields to the engine's own with the budget beside it;
// an owner's other lines stay; a current file is never rewritten.
func TestKindsMigrateToOneEngine(t *testing.T) {
	ctx := context.Background()
	paths := NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, paths); err != nil {
		t.Fatal(err)
	}
	current, _ := os.ReadFile(filepath.Join(kindsDir(paths), "research.yaml"))
	currentQuick, _ := os.ReadFile(filepath.Join(kindsDir(paths), "quick_chat.yaml"))
	head := strings.Join(strings.Split(string(current), "\n")[:5], "\n") + "\n" // the shipped comments
	// the header 27–30 shipped, as a literal: the carry must drop its engine sentence by content
	oldHead := strings.Replace(head, "# section); "+string(rune(96))+"key!"+string(rune(96))+" must resolve or the run fails.", "# section); "+string(rune(96))+"engine.key:"+string(rune(96))+" only when that engine runs; "+string(rune(96))+"key!"+string(rune(96))+" must resolve or the run fails.", 1)
	osName, _ := osSectionFor("auto", "linux")
	cases := map[string]struct{ quick, research, wantResearch, wantQuick string }{
		"28's shape": {
			quick:        head + "- role!: role.md\n- soul: soul.md\n- os: " + osName + ".md\n- method: method.md\n- context: $recall\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- soul: soul.md\n- os: " + osName + ".md\n- eino.tools: tools.md\n- eino.protocol: research-protocol.md\n- method: method.md\n- einohand.protocol: " + HandResearchPromptName + "\n- einohand.budget: $budget\n- context: $recall\n- eino.ward_step: $ward_step\n- einohand.ward_step: $karta_ward_step\n- skills: $skills\n- eino.roster: $roster\n",
			wantResearch: strings.Join(linesOf(string(current)), ""), wantQuick: strings.Join(linesOf(string(currentQuick)), ""),
		},
		"27's shape": {
			quick:        head + "- role!: role.md\n- method: method.md\n- context: $recall\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- method: method.md\n- protocol: research-protocol.md\n- context: $recall\n- eino.ward_step: $ward_step\n- einohand.ward_step: $karta_ward_step\n- skills: $skills\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- method: method.md\n- protocol: " + HandResearchPromptName + "\n- budget: $budget\n- context: $recall\n- skills: $skills\n- mcp: $mcp\n",
			wantQuick:    "- role!: role.md\n- method: method.md\n- context: $recall\n",
		},
		"the pre-20 shape": {
			quick:        head + "- role!: role.md\n- method: method.md\n- context: $recall\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- method: method.md\n- protocol: research-protocol.md\n- context: $recall\n- skills: $skills\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- method: method.md\n- protocol: " + HandResearchPromptName + "\n- budget: $budget\n- context: $recall\n- skills: $skills\n- mcp: $mcp\n",
			wantQuick:    "- role!: role.md\n- method: method.md\n- context: $recall\n",
		},
		"an owner's selection": {
			quick:        head + "- role!: my-role.md\n- method: method.md\n- eino.roster: $roster\n",
			research:     head + "- role!: my-role.md\n- eino.tools: my-tools.md\n- eino.protocol: my-protocol.md\n- method: method.md\n- einohand.budget: $budget\n- alpha: alpha.md\n- einohand.ward_step: $karta_ward_step\n",
			wantResearch: "- role!: my-role.md\n- protocol: my-protocol.md\n- method: method.md\n- budget: $budget\n- alpha: alpha.md\n",
			wantQuick:    "- role!: my-role.md\n- method: method.md\n",
		},
		"no method line": {
			quick:        head + "- role!: role.md\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- protocol: research-protocol.md\n- context: $recall\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- protocol: " + HandResearchPromptName + "\n- budget: $budget\n- context: $recall\n",
			wantQuick:    "- role!: role.md\n",
		},
		"a comment after the method": {
			quick:        head + "- role!: role.md\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- method: method.md\n# the dynamic sections\n- context: $recall\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- method: method.md\n- protocol: " + HandResearchPromptName + "\n- budget: $budget\n- context: $recall\n",
			wantQuick:    "- role!: role.md\n",
		},
		"the two-engine header": {
			quick:        oldHead + "- role!: role.md\n- method: method.md\n- eino.roster: $roster\n",
			research:     oldHead + "- role!: role.md\n- method: method.md\n- protocol: research-protocol.md\n- context: $recall\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- method: method.md\n- protocol: " + HandResearchPromptName + "\n- budget: $budget\n- context: $recall\n",
			wantQuick:    "- role!: role.md\n- method: method.md\n",
		},
		"eino's protocol beside the hand's": {
			quick:        head + "- role!: role.md\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- eino.protocol: my-protocol.md\n- method: method.md\n- einohand.protocol: " + HandResearchPromptName + "\n- einohand.budget: $budget\n- context: $recall\n- einohand.ward_step: $karta_ward_step\n",
			wantResearch: "- role!: role.md\n- protocol: " + HandResearchPromptName + "\n- method: method.md\n- budget: $budget\n- context: $recall\n", // the hand's line takes eino's place, in place
			wantQuick:    "- role!: role.md\n",
		},
		"a required protocol, twice": {
			quick:        head + "- role!: role.md\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- method: method.md\n- protocol!: my-protocol.md\n- protocol: research-protocol.md\n- context: $recall\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- method: method.md\n- protocol!: my-protocol.md\n- budget: $budget\n- context: $recall\n",
			wantQuick:    "- role!: role.md\n",
		},
		"a kept protocol below the dynamic line": {
			quick:        head + "- role!: role.md\n- eino.roster: $roster\n",
			research:     head + "- role!: role.md\n- method: method.md\n- context: $recall\n- eino.protocol: my-protocol.md\n- eino.roster: $roster\n",
			wantResearch: "- role!: role.md\n- method: method.md\n- context: $recall\n- protocol: my-protocol.md\n- budget: $budget\n",
			wantQuick:    "- role!: role.md\n",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			home := NewPaths(t.TempDir())
			if err := os.MkdirAll(kindsDir(home), 0o755); err != nil {
				t.Fatal(err)
			}
			rp := filepath.Join(kindsDir(home), "research.yaml")
			qp := filepath.Join(kindsDir(home), "quick_chat.yaml")
			if err := os.WriteFile(rp, []byte(c.research), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(qp, []byte(c.quick), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := Bootstrap(ctx, home); err != nil {
				t.Fatalf("boot: %v", err)
			}
			got, _ := os.ReadFile(rp)
			if gotLines := linesOf(string(got)); strings.Join(gotLines, "") != c.wantResearch {
				t.Fatalf("research.yaml = %q, want %q", gotLines, c.wantResearch)
			}
			if strings.Contains(string(got), "engine.key:") || (name != "the two-engine header" && !strings.HasPrefix(string(got), strings.TrimSpace(head)+"\n")) {
				t.Fatalf("the shipped comments did not stay:\n%s", got)
			}
			if info, err := os.Stat(rp); err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("the carried kind lost its mode: %v %v", info, err)
			}
			gotQuick, _ := os.ReadFile(qp)
			if gotLines := linesOf(string(gotQuick)); strings.Join(gotLines, "") != c.wantQuick {
				t.Fatalf("quick_chat.yaml = %q, want %q", gotLines, c.wantQuick)
			}
			if _, err := sysprompt.ParseKind(sysprompt.KindResearch, got); err != nil {
				t.Fatalf("the carried kind must parse: %v", err)
			}
			if name == "a comment after the method" {
				c, b, x := strings.Index(string(got), "# the dynamic sections"), strings.Index(string(got), "- budget: $budget"), strings.Index(string(got), "- context: $recall")
				if b >= c || c >= x { // the inserted static lines go above the comment, the comment stays above its dynamic section
					t.Fatalf("the owner's comment moved away from its section:\n%s", got)
				}
			}
			// idempotent: the next boot rewrites nothing
			past := time.Now().Add(-2 * time.Hour)
			_ = os.Chtimes(rp, past, past)
			if err := Bootstrap(ctx, home); err != nil {
				t.Fatal(err)
			}
			if after, err := os.Stat(rp); err != nil || !after.ModTime().Equal(past) {
				t.Fatalf("a current kind was rewritten on the next boot: %v", err)
			}
		})
	}
}

// TestHandResearchSeedsOnAMarkedHome (28, kept through 31): a home the 27
// build marked never re-enters the seeding loop, so the engine's guidance
// seeds under its own marker.
func TestHandResearchSeedsOnAMarkedHome(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ConfigDir(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	body := filepath.Join(paths.ConfigDir("prompts"), HandResearchPromptName)
	if err := os.Remove(body); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(paths.Home, handResearchSeedMarker)); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(body); string(got) != handResearchBody {
		t.Fatalf("a marked home did not seed the engine's protocol (%d bytes)", len(got))
	}
	mine := handResearchBody + "\n(my line)\n"
	if err := os.WriteFile(body, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(body); string(got) != mine {
		t.Fatal("the owner's protocol file was rewritten")
	}
}
