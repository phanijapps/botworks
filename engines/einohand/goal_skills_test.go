package einohand

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"

	"github.com/cloudwego/eino/schema"
)

// S6 — a goal run loads skills under its own allowance. Each test fails on
// its plant (docs/architecture/design/skills-decision-model-s6.md).

// TestGoalRunLoadsSkillsUnderItsOwnAllowance: a goal run's plane offers the
// verb; nine loads in one run deliver eight and refuse the ninth with the
// run's limit — not the exchange's three; a run without roots lists and
// searches but cannot load.
func TestGoalRunLoadsSkillsUnderItsOwnAllowance(t *testing.T) {
	root, rows := skillFixture(t, map[string]string{"alpha": "PROCEDURE-ALPHA\n"})
	var script []scriptStep
	for i := range 9 {
		script = append(script, scriptStep{calls: []schema.ToolCall{{ID: fmt.Sprintf("l%d", i), Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta skill load alpha")}}}})
	}
	h := newHarness(t, append(script, scriptStep{text: "done"})...)
	h.skillRows = func(string) []registry.SkillEntry { return rows }
	h.skillRoots = func(string) handskills.LoadRoots { return underRoot(root) }
	ch, err := h.run(context.Background(), "use the skill")
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	saved, _ := h.st.Replay("s-"+t.Name(), 0, 100)
	var loads []string
	for _, r := range saved {
		if r.Role == "tool" {
			loads = append(loads, r.Content)
		}
	}
	if len(loads) != 9 {
		t.Fatalf("nine load calls, nine tool rows, got %d:\n%s", len(loads), strings.Join(loads, "\n---\n"))
	}
	for i, content := range loads[:8] {
		if !strings.Contains(content, "PROCEDURE-ALPHA") {
			t.Fatalf("load %d delivers the body:\n%s", i+1, content)
		}
	}
	if !strings.Contains(loads[8], "this run has loaded 8 of its 8 skills") {
		t.Fatalf("the ninth load is refused with the run's limit — eight, not three:\n%s", loads[8])
	}
	// a run without roots: the verb is not offered
	bare := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "l", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta skill load alpha")}}}}, scriptStep{text: "done"})
	bare.skillRows = func(string) []registry.SkillEntry { return rows }
	ch, _ = bare.run(context.Background(), "use the skill")
	for range ch {
	}
	saved, _ = bare.st.Replay("s-"+t.Name(), 0, 100)
	refused := false
	for _, r := range saved {
		if r.Role == "tool" {
			refused = strings.Contains(r.Content, "["+CodeNotOffered+"]")
		}
	}
	if !refused {
		t.Fatalf("without roots a goal run's plane does not offer the verb:\n%+v", saved)
	}
}

// TestWithoutSkillsTakesTheVerb: an agent with `skills: false` loses the
// loader with the listing and the search — a delegated agent cannot load
// what it was told not to.
func TestWithoutSkillsTakesTheVerb(t *testing.T) {
	kept := withoutSkills([]domain.Tool{&fakeTool{name: SkillListName}, &fakeTool{name: SkillSearchName}, &fakeTool{name: SkillLoadName}, &fakeTool{name: SkillReadName}, &fakeTool{name: "memory_recall"}})
	if len(kept) != 1 || kept[0].Def().Name != "memory_recall" {
		t.Fatalf("skills: false strips list, search, load and read, nothing else: %+v", kept)
	}
}

// TestGoalRunReadsASkillsFile (S8): a goal run's plane offers the read verb
// beside the load, and a file beside a skill comes back through it.
func TestGoalRunReadsASkillsFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "alpha", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "alpha", "SKILL.md"), []byte("---\nname: alpha\ndescription: The alpha procedure\n---\n\nPROCEDURE-ALPHA\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "alpha", "references", "notes.md"), []byte("THE NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, errs := registry.ScanSkillDir(root, "user")
	if len(errs) > 0 || len(rows) != 1 {
		t.Fatalf("scan: %v %d", errs, len(rows))
	}
	h := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "r", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta skill read alpha references/notes.md")}}}}, scriptStep{text: "done"})
	h.skillRows = func(string) []registry.SkillEntry { return rows }
	h.skillRoots = func(string) handskills.LoadRoots { return underRoot(root) }
	ch, err := h.run(context.Background(), "read the notes")
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	saved, _ := h.st.Replay("s-"+t.Name(), 0, 100)
	for _, r := range saved {
		if r.Role == "tool" && strings.Contains(r.Content, "THE NOTES") {
			return
		}
	}
	t.Fatalf("a goal run reads a skill's file through the verb:\n%+v", saved)
}
