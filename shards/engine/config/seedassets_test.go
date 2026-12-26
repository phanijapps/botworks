package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// wantSeededSkills is the example skill shelf (operator prompt-craft set).
var wantSeededSkills = []string{"book-reader", "clean-code", "eagle-eye", "explain-like-socrates", "humanizer"}

// The embedded shelf is complete and carries its provenance footers.
// (The strict-loader and registry round-trip live in the external test
// package — seedassets_integration_test.go — which parses what
// Bootstrap actually wrote, keeping this file free of sibling imports.)
func TestSeedEmbedsComplete(t *testing.T) {
	for _, name := range wantSeededSkills {
		raw, err := seedFS.ReadFile("seedassets/skills/" + name + "/SKILL.md")
		if err != nil {
			t.Fatalf("read seed %s: %v", name, err)
		}
		if !strings.Contains(string(raw), "Seeded from ~/Documents/zbot/skills/") {
			t.Fatalf("%s: provenance footer missing", name)
		}
	}
	// book-reader bundles its references.
	for _, ref := range []string{"chunking.md", "epub.md", "pdf.md", "txt.md"} {
		if _, err := seedFS.ReadFile("seedassets/skills/book-reader/references/" + ref); err != nil {
			t.Fatalf("book-reader reference %s: %v", ref, err)
		}
	}
}

// Seeding is write-once: user edits survive re-bootstrap byte-for-byte.
func TestSeedExamplesNeverOverwrite(t *testing.T) {
	_, paths := tempHome(t)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	edited := filepath.Join(paths.AgentsDir, "planner-agent.example.md")
	if err := os.WriteFile(edited, []byte("# user-owned now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillMD := filepath.Join(paths.SkillsDir, "clean-code", "SKILL.md")
	if err := os.WriteFile(skillMD, []byte("---\nname: clean-code\ndescription: mine now\n---\ntuned by the user\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("re-Bootstrap: %v", err)
	}
	got, _ := os.ReadFile(edited)
	if string(got) != "# user-owned now\n" {
		t.Fatalf("agent edit overwritten: %q", got)
	}
	gotSkill, _ := os.ReadFile(skillMD)
	if !strings.Contains(string(gotSkill), "tuned by the user") {
		t.Fatalf("skill edit overwritten: %q", gotSkill)
	}
}

// Deleted examples do NOT resurrect on re-bootstrap (spec scenario).
func TestDeletedExampleStaysDeleted(t *testing.T) {
	_, paths := tempHome(t)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	victim := filepath.Join(paths.AgentsDir, "writing-agent.example.md")
	if err := os.Remove(victim); err != nil {
		t.Fatal(err)
	}
	skillVictim := filepath.Join(paths.SkillsDir, "humanizer")
	if err := os.RemoveAll(skillVictim); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("re-Bootstrap: %v", err)
	}
	if _, err := os.Stat(victim); !os.IsNotExist(err) {
		t.Fatal("deleted agent example resurrected")
	}
	if _, err := os.Stat(skillVictim); !os.IsNotExist(err) {
		t.Fatal("deleted skill example resurrected")
	}
	// The others remain.
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "planner-agent.example.md")); err != nil {
		t.Fatalf("untouched seed should remain: %v", err)
	}
}

// An EXISTING home (user config.yaml, pre-marker) receives the roster
// ONCE: missing examples are filled in, the user's files and config
// stay untouched, and the marker drops (phase-1 gate finding).
func TestUpgradeHomeReceivesRosterOnce(t *testing.T) {
	_, paths := tempHome(t)
	// Simulate a pre-roster install: user config, one OLD example agent
	// (the add-engine-delegation seed), no marker, no skills.
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	user := "engine: custom\nserver:\n    address: 127.0.0.1:9999\ncompaction:\n    max_context_tokens: 1000\n    reserve_output_tokens: 100\n"
	if err := os.WriteFile(paths.ConfigFile, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(paths.AgentsDir, "research-agent.example.md")
	if err := os.WriteFile(old, []byte("---\nname: research-agent\ndescription: the old seed, user-edited\n---\nold body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("upgrade Bootstrap: %v", err)
	}
	// config.yaml untouched.
	got, _ := os.ReadFile(paths.ConfigFile)
	if string(got) != user {
		t.Fatalf("user config overwritten:\n%s", got)
	}
	// The user-owned old seed is untouched.
	gotOld, _ := os.ReadFile(old)
	if !strings.Contains(string(gotOld), "user-edited") {
		t.Fatalf("user-owned example overwritten: %q", gotOld)
	}
	// Missing examples arrived.
	for _, name := range []string{"planner-agent.example.md", "adversarial-reviewer.example.md"} {
		if _, err := os.Stat(filepath.Join(paths.AgentsDir, name)); err != nil {
			t.Fatalf("upgrade missing %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(paths.SkillsDir, "clean-code", "SKILL.md")); err != nil {
		t.Fatalf("upgrade missing skill: %v", err)
	}
	// The marker dropped — and a deletion after the upgrade sticks.
	if err := os.Remove(filepath.Join(paths.AgentsDir, "builder-agent.example.md")); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "builder-agent.example.md")); !os.IsNotExist(err) {
		t.Fatal("post-marker deletion resurrected")
	}
}

// A seeding run that fails leaves no marker, so a retry completes the
// roster (phase-1 gate finding). Cancellation before the first file
// stands in for a mid-seed failure.
func TestInterruptedSeedingRetries(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := ensureDirs(paths); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled before seeding: every seed file is skipped
	if err := seedRoster(ctx, paths); err == nil {
		t.Fatal("cancelled seedRoster must fail")
	}
	if _, err := os.Stat(filepath.Join(paths.Home, exampleRosterMarker)); !os.IsNotExist(err) {
		t.Fatal("failed seeding must not drop the marker")
	}
	// A retried (live) bootstrap completes the roster.
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("retry Bootstrap: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "planner-agent.example.md")); err != nil {
		t.Fatalf("retry did not seed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.SkillsDir, "eagle-eye", "SKILL.md")); err != nil {
		t.Fatalf("retry did not seed skills: %v", err)
	}
}

// Interruption between temp-write and publish leaves an INERT leftover
// (a dotfile the loaders skip) and never a partial destination — the
// retry then publishes complete content (phase-2 gate finding).
func TestInterruptedPublishLeavesNoPartialDestination(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Simulate a crashed writer: a stale temp dotfile, no destination.
	stale, err := os.CreateTemp(paths.AgentsDir, ".seed-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stale.WriteString("partial bytes from a crashed process"); err != nil {
		t.Fatal(err)
	}
	stale.Close()
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap after crash: %v", err)
	}
	// The destination is COMPLETE content, never the partial bytes.
	got, err := os.ReadFile(filepath.Join(paths.AgentsDir, "research-agent.example.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "partial bytes") {
		t.Fatal("partial temp content leaked into a destination")
	}
	if !strings.Contains(string(got), "Research contract") {
		t.Fatal("seed content incomplete")
	}
}

// Concurrent bootstraps over one home stay consistent: complete roster,
// exactly one marker, no failures (phase-2 gate finding; run under
// -race by the suite).
func TestConcurrentBootstrap(t *testing.T) {
	paths := NewPaths(t.TempDir())
	const writers = 4
	var wg sync.WaitGroup
	errs := make([]error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = Bootstrap(context.Background(), paths)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	for _, name := range []string{"planner-agent.example.md", "writing-agent.example.md", "adversarial-reviewer.example.md"} {
		got, err := os.ReadFile(filepath.Join(paths.AgentsDir, name))
		if err != nil {
			t.Fatalf("%s missing after concurrent bootstrap: %v", name, err)
		}
		if !strings.Contains(string(got), "Seeded from ~/Documents/zbot/agents/") {
			t.Fatalf("%s incomplete", name)
		}
	}
	// Exactly one marker.
	marker, err := os.ReadDir(paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range marker {
		if e.Name() == exampleRosterMarker {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("marker count: %d", count)
	}
	// No leftover temp files after a clean concurrent run.
	for _, e := range marker {
		if strings.HasPrefix(e.Name(), ".seed-") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}

// The persona seeds carry their own marker: a home already marked by
// the roster change still receives the persona ONCE (phase-1 gate
// finding), and persona deletions stick after that.
func TestPersonaSeedUpgradeAndLifecycle(t *testing.T) {
	_, paths := tempHome(t)
	// Simulate a pre-persona install: roster marker present, no prompts.
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Home, exampleRosterMarker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("upgrade Bootstrap: %v", err)
	}
	// The persona arrived.
	role := filepath.Join(paths.ConfigDir("prompts"), "role.md")
	if _, err := os.Stat(role); err != nil {
		t.Fatalf("upgrade must seed role.md: %v", err)
	}
	// Edit + delete stick after the persona marker dropped.
	if err := os.WriteFile(role, []byte("# my own role\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(paths.ConfigDir("prompts"), "soul.md")); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(role)
	if string(got) != "# my own role\n" {
		t.Fatalf("persona edit overwritten: %q", got)
	}
	if _, err := os.Stat(filepath.Join(paths.ConfigDir("prompts"), "soul.md")); !os.IsNotExist(err) {
		t.Fatal("deleted persona resurrected")
	}
}

// TestPersonaV2UpgradeMarkedHome (final-review P2-1): in a
// persona-marked home, the v2 upgrade replaces only UNMODIFIED neutral
// v1 seeds; user-modified files and DELETIONS stick.
func TestPersonaV2UpgradeMarkedHome(t *testing.T) {
	_, paths := tempHome(t)
	if err := os.MkdirAll(paths.ConfigDir("prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	role := filepath.Join(paths.ConfigDir("prompts"), "role.md")
	soul := filepath.Join(paths.ConfigDir("prompts"), "soul.md")
	osLinux := filepath.Join(paths.ConfigDir("prompts"), "os-linux.md")
	// role: unmodified v1 → replaced. soul: user-edited → untouched.
	// os-linux: DELETED → stays deleted.
	if err := os.WriteFile(role, []byte(personaV1Bodies["role.md"]), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(soul, []byte("# my own soul\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Home, personaSeedMarker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("upgrade Bootstrap: %v", err)
	}
	raw, _ := os.ReadFile(role)
	if string(raw) == personaV1Bodies["role.md"] {
		t.Fatal("unmodified v1 seed must upgrade to the operator set")
	}
	if v1, ok := personaV1Bodies["role.md"]; ok {
		_ = v1
	}
	newBody, err := seedFS.ReadFile("seedassets/prompts/role.md")
	if err != nil || string(raw) != string(newBody) {
		t.Fatalf("role must equal the operator seed: %v", err)
	}
	got, _ := os.ReadFile(soul)
	if string(got) != "# my own soul\n" {
		t.Fatalf("user edit clobbered: %q", got)
	}
	if _, err := os.Stat(osLinux); !os.IsNotExist(err) {
		t.Fatal("deleted persona resurrected")
	}
	// Both markers now present: re-bootstrap is a no-op.
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(soul)
	if string(got) != "# my own soul\n" {
		t.Fatalf("post-marker edit clobbered: %q", got)
	}
}

// The intent analyst seeds under its OWN marker: a home already marked
// by the roster change receives it on upgrade exactly once, and an edit
// or deletion after that is final.
func TestSeedIntentAnalystOnce(t *testing.T) {
	home, paths := tempHome(t)
	// A pre-analyst home: the roster marker already present, no analyst.
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, exampleRosterMarker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, personaSeedV2Marker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("upgrade Bootstrap: %v", err)
	}
	seeded := filepath.Join(paths.AgentsDir, "intent-analyst.md")
	raw, err := os.ReadFile(seeded)
	if err != nil {
		t.Fatalf("analyst not seeded on a marked home: %v", err)
	}
	for _, want := range []string{"name: intent-analyst", "tools: []", "max_depth: 0", "prompt: intent-analysis", "display_name: Intent Analyst"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("seed lacks %q:\n%s", want, raw)
		}
	}
	if _, err := os.Stat(filepath.Join(home, intentAnalystSeedMarker)); err != nil {
		t.Fatalf("analyst marker missing: %v", err)
	}
	// An edit survives; a deletion sticks.
	if err := os.WriteFile(seeded, []byte("---\nname: intent-analyst\ndescription: mine\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(seeded); !strings.Contains(string(got), "mine") {
		t.Fatalf("analyst edit overwritten: %q", got)
	}
	if err := os.Remove(seeded); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(seeded); !os.IsNotExist(err) {
		t.Fatal("post-marker deletion resurrected the analyst")
	}
}

// The honesty-contract upgrade: a home seeded before it gets the new
// research/builder seeds ONCE and only when its copies are still the
// earlier seeds byte-for-byte; a user-edited copy is never touched; the
// marker drops so later deletions stick.
func TestSeedHonestyUpgrade(t *testing.T) {
	home, paths := tempHome(t)
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// An already-seeded home: roster + persona markers present, the v1
	// research seed verbatim, the builder seed user-edited.
	for _, m := range []string{exampleRosterMarker, personaSeedMarker, personaSeedV2Marker} {
		if err := os.WriteFile(filepath.Join(home, m), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	research := filepath.Join(paths.AgentsDir, "research-agent.example.md")
	if err := os.WriteFile(research, []byte(agentHonestyV1Bodies["research-agent.example.md"]), 0o644); err != nil {
		t.Fatal(err)
	}
	builder := filepath.Join(paths.AgentsDir, "builder-agent.example.md")
	edited := agentHonestyV1Bodies["builder-agent.example.md"] + "\nmy own note\n"
	if err := os.WriteFile(builder, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("upgrade Bootstrap: %v", err)
	}
	got, _ := os.ReadFile(research)
	if !strings.Contains(string(got), "## Honesty contract") || !strings.Contains(string(got), "require_tool_use: true") {
		t.Fatalf("the unmodified research seed must upgrade:\n%s", got)
	}
	gotB, _ := os.ReadFile(builder)
	if string(gotB) != edited {
		t.Fatalf("a user-edited builder seed must be untouched:\n%s", gotB)
	}
	if _, err := os.Stat(filepath.Join(home, agentHonestySeedMarker)); err != nil {
		t.Fatalf("honesty marker missing: %v", err)
	}
	// Post-marker: deleting the research seed sticks across bootstraps.
	if err := os.Remove(research); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(research); !os.IsNotExist(err) {
		t.Fatal("post-marker deletion must stick")
	}
}

// The reasoning-effort upgrade (engine-adk-spine D5): a home whose builder
// seed is still the post-honesty seed byte-for-byte gets
// `reasoning_effort: low` ONCE; a user-edited copy is never touched; the
// marker drops so the upgrade never repeats.
func TestSeedEffortUpgrade(t *testing.T) {
	home, paths := tempHome(t)
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{exampleRosterMarker, personaSeedMarker, personaSeedV2Marker, agentHonestySeedMarker} {
		if err := os.WriteFile(filepath.Join(home, m), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	builder := filepath.Join(paths.AgentsDir, "builder-agent.example.md")
	if err := os.WriteFile(builder, []byte(agentEffortV2Bodies["builder-agent.example.md"]), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("upgrade Bootstrap: %v", err)
	}
	got, _ := os.ReadFile(builder)
	if !strings.Contains(string(got), "reasoning_effort: low") || !strings.Contains(string(got), "## Honesty contract") {
		t.Fatalf("the unmodified builder seed must gain the effort and keep the honesty contract:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(home, agentEffortSeedMarker)); err != nil {
		t.Fatalf("effort marker missing: %v", err)
	}
	edited := string(got) + "\nmy own note\n"
	if err := os.WriteFile(builder, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, agentEffortSeedMarker)); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	got2, _ := os.ReadFile(builder)
	if string(got2) != edited {
		t.Fatalf("a user-edited builder seed must be untouched by the effort upgrade:\n%s", got2)
	}
}

// An upgraded home's tools.md: the pre-15 seed (a hand-kept tool list and a
// "Coming" paragraph) is replaced once with the roster-era seed (15); an
// operator-edited copy is the operator's; a deleted one stays deleted; the
// marker makes it once.
func TestToolsPromptUpgradeOnce(t *testing.T) {
	home, paths := tempHome(t)
	if err := os.MkdirAll(paths.ConfigDir("prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(paths.ConfigDir("prompts"), "tools.md")
	if err := os.WriteFile(dst, []byte(toolsPromptPrevious()[0]), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := upgradeToolsPrompt(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := seedAssetFSRead(context.Background(), "seedassets/prompts/tools.md")
	if string(got) != want {
		t.Fatalf("unedited pre-15 tools.md not upgraded:\n%s", got)
	}
	// "Dropping" the marker places it: seedExamples checks it and never
	// upgrades this home again.
	if _, err := os.Stat(filepath.Join(home, toolsRosterSeedMarker)); err != nil {
		t.Fatal("the marker was not placed — the upgrade would run again")
	}
	if err := upgradeToolsPrompt(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if got, _ = os.ReadFile(dst); string(got) != want {
		t.Fatal("a second upgrade changed the file")
	}
	// An edited copy is the operator's.
	if err := os.WriteFile(dst, []byte(toolsPromptPrevious()[0]+"\nmy note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := upgradeToolsPrompt(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if got, _ = os.ReadFile(dst); string(got) != toolsPromptPrevious()[0]+"\nmy note\n" {
		t.Fatalf("an edited tools.md was overwritten:\n%s", got)
	}
	// A deleted one stays deleted.
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if err := upgradeToolsPrompt(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("a deleted tools.md was resurrected (%v)", err)
	}
}

// Every seeded variant of the pre-15 tools.md upgrades — the bodies before
// the capability was renamed carried a retired heading, and a home whose
// marker was placed by the narrower first cut heals on its next bootstrap.
func TestToolsPromptUpgradeAcceptsEverySeededVariant(t *testing.T) {
	_, paths := tempHome(t)
	if err := os.MkdirAll(paths.ConfigDir("prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(paths.ConfigDir("prompts"), "tools.md")
	if err := os.WriteFile(dst, []byte(toolsPromptPrevious()[1]), 0o644); err != nil {
		t.Fatal(err)
	}
	// The retired heading, as homes seeded before the rename have it.
	if err := os.WriteFile(dst, []byte(strings.Replace(toolsPromptPrevious()[1], "## memory (alaya)", "## memory (chitta)", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := upgradeToolsPrompt(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	want, _ := seedAssetFSRead(context.Background(), "seedassets/prompts/tools.md")
	if got, _ := os.ReadFile(dst); string(got) != want {
		t.Fatalf("the retired-heading variant was not upgraded")
	}
	// The marker placed, the file still a previous body (the first cut's
	// narrow match): seedExamples' condition upgrades it anyway.
	if err := os.WriteFile(dst, []byte(toolsPromptPrevious()[0]), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := dropMarker(filepath.Join(paths.Home, toolsRosterSeedMarker)); err != nil {
		t.Fatal(err)
	}
	if !markerExists(paths.Home, toolsRosterSeedMarker) || !installedToolsPromptIsPrevious(paths) {
		t.Fatal("the setup does not reproduce a marked home with a stale copy")
	}
	if err := upgradeToolsPrompt(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != want {
		t.Fatal("a marked home with a stale copy was not healed")
	}
}
