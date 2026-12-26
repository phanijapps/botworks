package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadedAgentReg(t *testing.T) (*Registry, string, string) {
	t.Helper()
	home := t.TempDir()
	agDir := filepath.Join(home, "agents")
	if err := os.MkdirAll(agDir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := New()
	r.LoadAll(Dirs{Agents: agDir})
	return r, home, agDir
}

func TestInlineAgentMarkdownRoundTrip(t *testing.T) {
	r, _, dir := loadedAgentReg(t)
	const source = "\ufeff# Persona\r\n\r\nBe precise.\n\n"
	created, err := r.CreateAgent(AgentSpec{
		Name: "author", Soul: source, OperatingInstructions: &OperatingInstructions{Identity: source},
	})
	if err != nil || created.Soul != source || created.OperatingInstructions == nil || created.OperatingInstructions.Identity != source {
		t.Fatalf("round trip: %+v, %v", created, err)
	}
	if created.SoulRevision != "" {
		t.Fatal("inline Soul has a file reference")
	}
	if _, err = os.Stat(filepath.Join(dir, "author")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected sidecar directory: %v", err)
	}
	if _, err = decodeAgentYAML([]byte("name: author\nsoul_revision: legacy\noperating_instructions:\n  soul: ''\n")); err == nil {
		t.Fatal("mixed representations were accepted")
	}
}

func TestAgentSoulRevisionRoundTripAndExternalEdit(t *testing.T) {
	r, _, agents := loadedAgentReg(t)
	const original = "# Persona\r\n\r\nBe precise.\n"
	const external = "# Externally edited\n"
	legacy := strings.Repeat("a", 64)
	name := "author"
	path := filepath.Join(agents, name, legacy, "SOUL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := AgentSpec{Name: name, SoulRevision: legacy, OperatingInstructions: &OperatingInstructions{
		Goal: "Organize notes", Workflow: "Find sources", Guardrails: "Ask before writing",
	}}
	raw, err := marshalAgentYAML(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(agents, name+".yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r.LoadAll(Dirs{Agents: agents})
	created := r.Snapshot().Agents[name]
	if created.Soul != original {
		t.Fatalf("load legacy Soul: %+v", created)
	}
	readback, err := r.UpdateAgent(name, spec, AgentUpdateOptions{Revision: AgentRevision(created), Soul: &created.Soul})
	if err != nil || readback.SoulRevision != legacy {
		t.Fatalf("unchanged Soul triggered conversion: %+v, %v", readback, err)
	}
	if err := os.WriteFile(path, []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.UpdateAgent(name, spec, AgentUpdateOptions{Revision: AgentRevision(readback)}); !errors.Is(err, ErrAgentRevision) {
		t.Fatalf("stale edit: %v", err)
	}
	fresh := r.Snapshot().Agents[name]
	tooLarge := strings.Repeat("\x00", agentBodyLimit)
	_, err = r.UpdateAgent(name, spec, AgentUpdateOptions{
		Revision: AgentRevision(fresh), PromptPatch: &AgentPromptPatch{SystemPrompt: &tooLarge},
	})
	if err == nil {
		t.Fatal("accepted a manifest larger than the YAML limit")
	}
	stillSaved, err := r.AgentForPreview(name, AgentRevision(fresh))
	if err != nil || stillSaved.SoulRevision != legacy || stillSaved.Soul != external {
		t.Fatalf("failed conversion touched the saved Soul: %+v, %v", stillSaved, err)
	}
	goal := "Make decisions easier to find."
	updated, err := r.UpdateAgent(name, spec, AgentUpdateOptions{
		Revision: AgentRevision(fresh), PromptPatch: &AgentPromptPatch{Instructions: &OperatingInstructionsPatch{Goal: &goal}},
	})
	if err != nil || updated.Soul != external || updated.SoulRevision != "" {
		t.Fatalf("convert Soul: %+v, %v", updated, err)
	}
	if old, err := os.ReadFile(path); err != nil || string(old) != external {
		t.Fatalf("legacy source was modified: %q, %v", old, err)
	}
	empty := ""
	reset, err := r.UpdateAgent(name, AgentSpec{}, AgentUpdateOptions{
		Revision: AgentRevision(updated), PromptPatch: &AgentPromptPatch{Soul: &empty},
	})
	if err != nil || reset.Soul != "" || reset.SoulRevision != "" || reset.OperatingInstructions == nil {
		t.Fatalf("reset Soul: %+v, %v", reset, err)
	}
}

func TestAgentCRUDTriStateToolsMCPsAndSecurity(t *testing.T) {
	r, home, agDir := loadedAgentReg(t)
	extDir := t.TempDir()

	noSkills := false
	noRecall := false
	created, err := r.CreateAgent(AgentSpec{
		Name:         "coder",
		DisplayName:  "Coder",
		Description:  "Writes Go",
		Folder:       extDir,
		Tools:        []string{}, // explicit empty = ZERO tools
		MCPs:         []string{}, // explicit empty = ZERO MCPs
		Skills:       &noSkills,
		MemoryRecall: &noRecall,
		Compaction:   "clear",
		MaxSteps:     24,
		MaxParallel:  4,
		SystemPrompt: "Line 1\nLine 2\n",
	})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	if created.Tools == nil || len(created.Tools) != 0 {
		t.Fatalf("tools: [] must stay non-nil empty after reload, got %#v", created.Tools)
	}
	if created.MCPs == nil || len(created.MCPs) != 0 {
		t.Fatalf("mcps: [] must stay non-nil empty after reload, got %#v", created.MCPs)
	}
	if created.SystemPrompt != "Line 1\nLine 2\n" {
		t.Fatalf("multiline system_prompt did not round-trip verbatim: %q", created.SystemPrompt)
	}

	// Cold reload from disk verifies exact YAML serialization.
	r2 := New()
	snap2, errs := r2.LoadAll(Dirs{Agents: agDir})
	if len(errs) != 0 {
		t.Fatalf("cold reload errors: %+v", errs)
	}
	reloaded := snap2.Agents["coder"]
	if reloaded.Tools == nil || len(reloaded.Tools) != 0 || reloaded.MCPs == nil || len(reloaded.MCPs) != 0 {
		t.Fatalf("cold reload lost empty tools/mcps: tools=%#v mcps=%#v", reloaded.Tools, reloaded.MCPs)
	}

	// Duplicate create fails with ErrDuplicateName.
	if _, err := r.CreateAgent(AgentSpec{Name: "coder"}); !hasMutCode(err, ErrDuplicateName) {
		t.Fatalf("want ErrDuplicateName, got %v", err)
	}
	// Leading-digit name fails ErrInvalidName; system agent fails ErrProtected.
	if _, err := r.CreateAgent(AgentSpec{Name: "100-agent"}); !hasMutCode(err, ErrInvalidName) {
		t.Fatalf("want ErrInvalidName for leading digit, got %v", err)
	}
	if _, err := r.CreateAgent(AgentSpec{Name: "intent-analyst"}); !hasMutCode(err, ErrProtected) {
		t.Fatalf("want ErrProtected for system agent, got %v", err)
	}
	// Home ancestor folders ("~", "/", parent of home) and regular files fail closed.
	regFile := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(regFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, badFolder := range []string{"~", "/", filepath.Dir(home), filepath.Join(home, "data"), regFile} {
		if _, err := r.CreateAgent(AgentSpec{Name: "bad-folder", Folder: badFolder}); !hasMutCode(err, ErrInvalidManifest) {
			t.Fatalf("folder %q must fail ErrInvalidManifest, got %v", badFolder, err)
		}
	}

	// Update preserves legacy fields on disk and switches to ward cleanly.
	updated, err := r.UpdateAgent("coder", AgentSpec{
		Description:  "Updated description",
		Ward:         "My Ward",
		SystemPrompt: "Updated body",
	}, AgentUpdateOptions{})
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	if updated.Ward != "My Ward" || updated.Folder != "" || updated.Tools != nil || updated.Description != "Updated description" {
		t.Fatalf("updated spec mismatch: %+v", updated)
	}

	// Delete removes file and snapshot entry.
	if err := r.DeleteAgent("coder"); err != nil {
		t.Fatalf("DeleteAgent: %v", err)
	}
	if _, ok := r.Snapshot().Agents["coder"]; ok {
		t.Fatal("deleted agent still in snapshot")
	}
	if err := r.DeleteAgent("coder"); !hasMutCode(err, ErrNotFound) {
		t.Fatalf("second delete want ErrNotFound, got %v", err)
	}
}

func TestAgentConflictsRefuseUpdateDeleteAndPreserveLegacyOnUpdate(t *testing.T) {
	r, _, agDir := loadedAgentReg(t)
	// Hand-authored legacy keys preserved across UpdateAgent.
	legacyYAML := "name: leg\ndescription: old\nreasoning_effort: low\nrequire_tool_use: true\nmax_output_tokens: 4096\nsystem_prompt: old\n"
	if err := os.WriteFile(filepath.Join(agDir, "leg.yaml"), []byte(legacyYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	// Duplicate declared name across two files.
	if err := os.WriteFile(filepath.Join(agDir, "a.yaml"), []byte("name: dup\ndescription: a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agDir, "b.yaml"), []byte("name: dup\ndescription: b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Leftover .md file surfaces loud LoadError.
	if err := os.WriteFile(filepath.Join(agDir, "leftover.md"), []byte("---\nname: leftover\n---\nhi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.LoadAll(Dirs{Agents: agDir})

	foundLeftoverErr := false
	for _, le := range r.Errors() {
		if strings.Contains(le.Path, "leftover.md") && strings.Contains(le.Err.Error(), "unsupported agent file format") {
			foundLeftoverErr = true
		}
	}
	if !foundLeftoverErr {
		t.Fatalf("expected loud LoadError for leftover.md, got %+v", r.Errors())
	}

	if _, err := r.UpdateAgent("dup", AgentSpec{Description: "x"}, AgentUpdateOptions{}); !hasMutCode(err, ErrDuplicateName) {
		t.Fatalf("ambiguous update must fail ErrDuplicateName, got %v", err)
	}
	if err := r.DeleteAgent("dup"); !hasMutCode(err, ErrDuplicateName) {
		t.Fatalf("ambiguous delete must fail ErrDuplicateName, got %v", err)
	}

	up, err := r.UpdateAgent("leg", AgentSpec{Description: "new", SystemPrompt: "new"}, AgentUpdateOptions{})
	if err != nil {
		t.Fatalf("UpdateAgent(leg): %v", err)
	}
	if up.ReasoningEffort != EffortLow || !up.RequireToolUse || up.MaxOutputTokens != 4096 {
		t.Fatalf("UpdateAgent dropped legacy keys: %+v", up)
	}
}

func TestAgentCapacityEnforced(t *testing.T) {
	r, _, agDir := loadedAgentReg(t)
	for i := 0; i < agentCapacity; i++ {
		body := fmt.Sprintf("name: a%03d\ndescription: d\n", i)
		if err := os.WriteFile(filepath.Join(agDir, fmt.Sprintf("a%03d.yaml", i)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.LoadAll(Dirs{Agents: agDir})
	if _, err := r.CreateAgent(AgentSpec{Name: "overflow"}); !hasMutCode(err, ErrCapacity) {
		t.Fatalf("want ErrCapacity, got %v", err)
	}
}

func TestAgentFolderRelativeDanglingSymlinkAndConcurrentMutationRace(t *testing.T) {
	r, home, agDir := loadedAgentReg(t)
	runsDir := filepath.Join(home, "runs")
	if err := os.MkdirAll(runsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlink outside home pointing into home/runs, plus a relative dangling
	// symlink inside it escaping to ../data/newdir (inside home!).
	outsideLink := filepath.Join(t.TempDir(), "link-to-runs")
	if err := os.Symlink(runsDir, outsideLink); err != nil {
		t.Fatal(err)
	}
	danglingRel := filepath.Join(runsDir, "dangling-rel")
	if err := os.Symlink(filepath.Join("..", "data", "newdir"), danglingRel); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateAgent(AgentSpec{Name: "rel-escape", Folder: filepath.Join(outsideLink, "dangling-rel")}); !hasMutCode(err, ErrInvalidManifest) {
		t.Fatalf("relative dangling symlink into home must fail ErrInvalidManifest, got %v", err)
	}

	// Concurrent Create/Update/LoadAll must remain race-free and consistent.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10; i++ {
			r.LoadAll(Dirs{Agents: agDir})
		}
	}()
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("race-%02d", i)
		if _, err := r.CreateAgent(AgentSpec{Name: name, Description: "r"}); err != nil {
			t.Fatalf("concurrent create %s: %v", name, err)
		}
		if _, err := r.UpdateAgent(name, AgentSpec{Description: "r2"}, AgentUpdateOptions{}); err != nil {
			t.Fatalf("concurrent update %s: %v", name, err)
		}
	}
	<-done
}

func hasMutCode(err error, want MutationErrorCode) bool {
	var me *MutationError
	return errors.As(err, &me) && me.Code == want
}

func TestAgentRolesOnRegistryReload(t *testing.T) {
	r, _, dir := loadedAgentReg(t)
	old := []byte("name: reviewer\ndescription: Reviews work\nward: legacy\n")
	if err := os.WriteFile(filepath.Join(dir, "reviewer.yaml"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"owner", "second"} {
		definition := fmt.Sprintf("name: %s\ntype: ward\nward: release\nward_default: true\n", name)
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(definition), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	snap, loadErrors := r.LoadAll(Dirs{Agents: dir})
	if len(loadErrors) != 2 || snap.Agents["reviewer"].EffectiveType() != AgentCompanion {
		t.Fatalf("legacy role or default diagnostics: %+v, %+v", snap.Agents, loadErrors)
	}
	if _, err := snap.DefaultWardAgent("release"); !errors.Is(err, ErrAgentAssignment) {
		t.Fatalf("ambiguous default resolved: %v", err)
	}
	if _, err := snap.RootAgent("reviewer", "legacy"); !errors.Is(err, ErrAgentAssignment) {
		t.Fatalf("legacy companion root allowed: %v", err)
	}
	off := false
	if _, err := r.UpdateAgent("second", AgentSpec{Ward: "release"}, AgentUpdateOptions{WardDefault: &off}); err != nil {
		t.Fatal(err)
	}
	owner, err := r.Snapshot().DefaultWardAgent("release")
	if err != nil || owner.Name != "owner" || r.Snapshot().Agents["second"].EffectiveType() != AgentWard {
		t.Fatalf("resolved default/type: %+v %v", owner, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "reviewer.yaml"))
	if err != nil || string(raw) != string(old) {
		t.Fatalf("legacy definition rewritten: %s %v", raw, err)
	}
}
