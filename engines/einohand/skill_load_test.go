package einohand

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hookslib "zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/registry"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

// S1 — `karta skill load NAME` behind the chat plane's command tool: the
// verb, its wire forms, and the review rule for a body longer than a hook is
// given to see. Each test fails on its plant
// (docs/architecture/design/skills-decision-model-s1.md).

// skillFixture makes a skills directory and scans it.
func skillFixture(t *testing.T, bodies map[string]string) (string, []registry.SkillEntry) {
	t.Helper()
	root := t.TempDir()
	for name, body := range bodies {
		dir := filepath.Join(root, strings.ReplaceAll(name, " ", "_"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: The "+name+" procedure\n---\n\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows, errs := registry.ScanSkillDir(root, "user")
	if len(errs) > 0 || len(rows) != len(bodies) {
		t.Fatalf("scan: %v (%d rows)", errs, len(rows))
	}
	return root, rows
}

func underRoot(root string) handskills.LoadRoots {
	return func(registry.SkillEntry) (string, bool) { return root, true }
}

func TestSkillLoadVerb(t *testing.T) {
	root, rows := skillFixture(t, map[string]string{"alpha": "PROCEDURE-ALPHA\n", "a name": "PROCEDURE-SPACED\n"})
	loader := handskills.NewLoadTool(func() []registry.SkillEntry { return rows }, underRoot(root))
	tool := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: []domain.Tool{loader}}, SessionID: "chat-default"})

	// one round: the model calls the shell route with a karta command
	r := tool.Exec(context.Background(), toolArgs("karta skill load alpha"))
	if r.Err != nil || r.ExecutedAs != "skill_load" || !strings.Contains(r.Output, "PROCEDURE-ALPHA") || !strings.Contains(r.Output, "Skill: alpha") {
		t.Fatalf("the verb loads the skill:\n%+v", r)
	}
	// a name with a space: quoted, or exact through --json
	for _, cmd := range []string{`karta skill load "a name"`, `karta skill load --json {"name":"a name"}`} {
		if r := tool.Exec(context.Background(), toolArgs(cmd)); r.Err != nil || !strings.Contains(r.Output, "PROCEDURE-SPACED") {
			t.Fatalf("%q loads the spaced name:\n%+v", cmd, r)
		}
	}
	// the help lists the verb with an example where the loader is offered
	help := tool.Exec(context.Background(), toolArgs("karta help"))
	if help.Err != nil || !strings.Contains(help.Output, "karta skill load NAME") {
		t.Fatalf("karta help lists the verb:\n%s", help.Output)
	}
	one := tool.Exec(context.Background(), toolArgs("karta help skill load"))
	if one.Err != nil || !strings.Contains(one.Output, `Example: karta skill load`) {
		t.Fatalf("the verb's help carries a working example:\n%s", one.Output)
	}
	// and omits it where the loader is not mounted
	bare := NewCommandTool(CommandToolOptions{Tools: fakeProvider{}, SessionID: "chat-default"})
	if help := bare.Exec(context.Background(), toolArgs("karta help")); strings.Contains(help.Output, "skill load") {
		t.Fatalf("no loader, no verb in the help:\n%s", help.Output)
	}
	if r := bare.Exec(context.Background(), toolArgs("karta skill load alpha")); !strings.HasPrefix(r.Output, "["+CodeNotOffered+"]") {
		t.Fatalf("the verb is refused where it is not offered:\n%s", r.Output)
	}
}

// decidingRunner is a hook runner with a fixed decision per event — the
// Context the registry's runner sets ("hooks": the keys that ran) included or
// withheld.
type decidingRunner struct {
	byEvent map[domain.HookEventName]domain.HookDecision
}

func (r decidingRunner) Run(_ context.Context, ev domain.HookEvent) (domain.HookDecision, error) {
	return r.byEvent[ev.Event], nil
}

func ran(keys ...string) domain.HookRunner {
	allow := domain.HookDecision{Action: domain.HookAllow, Context: map[string]any{"hooks": keys}}
	return decidingRunner{byEvent: map[domain.HookEventName]domain.HookDecision{domain.HookPreToolUse: allow, domain.HookPostToolUse: allow}}
}

func TestSkillLoadIsReviewedWhole(t *testing.T) {
	long := strings.Repeat("STEP\n", 2000) // 10 KB: past the 4 KiB a hook reviews
	root, rows := skillFixture(t, map[string]string{"long": long, "short": "ONE STEP\n"})
	loader := handskills.NewLoadTool(func() []registry.SkillEntry { return rows }, underRoot(root))
	run := func(hooks domain.HookRunner, cmd string) domain.Result {
		return NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: []domain.Tool{loader}}, Hooks: hooks, SessionID: "chat-default"}).Exec(context.Background(), toolArgs(cmd))
	}
	// a hook matched and cannot see the whole body: refused before it reaches chat
	r := run(ran("guard"), "karta skill load long")
	if !strings.HasPrefix(r.Output, "["+CodeDenied+"] refused: the skill's instructions are longer than a post-tool hook may review") || strings.Contains(r.Output, "STEP") {
		t.Fatalf("a long load with a matching hook is refused whole:\n%s", r.Output)
	}
	// no hook matched: delivered
	r = run(ran(), "karta skill load long")
	if r.Err != nil || !strings.HasPrefix(r.Output, "Skill: long") || !strings.HasSuffix(r.Output, "STEP\n") {
		t.Fatalf("a long load with no hook matched is delivered:\n%+v", r)
	}
	// a runner that cannot say whether a hook matched fails closed
	mute := decidingRunner{byEvent: map[domain.HookEventName]domain.HookDecision{
		domain.HookPreToolUse:  {Action: domain.HookAllow},
		domain.HookPostToolUse: {Action: domain.HookAllow},
	}}
	r = run(mute, "karta skill load long")
	if !strings.HasPrefix(r.Output, "["+CodeDenied+"] refused:") || strings.Contains(r.Output, "STEP") {
		t.Fatalf("a runner that cannot say fails closed for a long load:\n%s", r.Output)
	}
	// a short load is not subject to the rule: delivered with a hook matched
	r = run(ran("guard"), "karta skill load short")
	if r.Err != nil || !strings.Contains(r.Output, "ONE STEP") {
		t.Fatalf("a short load is delivered:\n%+v", r)
	}
	// an explicit block after the call suppresses the result, as for any capability
	blocking := decidingRunner{byEvent: map[domain.HookEventName]domain.HookDecision{
		domain.HookPreToolUse:  {Action: domain.HookAllow, Context: map[string]any{"hooks": []string{"guard"}}},
		domain.HookPostToolUse: {Action: domain.HookBlock, Reason: "no skills", Context: map[string]any{"hooks": []string{"guard"}}},
	}}
	r = run(blocking, "karta skill load short")
	if !strings.HasPrefix(r.Output, "["+CodeDenied+"] suppressed by a post-tool hook") || strings.Contains(r.Output, "ONE STEP") {
		t.Fatalf("an explicit block suppresses the load:\n%s", r.Output)
	}
	// the registry's runner is the one whose decision carries the keys that ran
	var _ domain.HookRunner = &hookslib.Runner{}
}

// S8 — `karta skill read NAME PATH`: a file beside a skill, admitted like
// the load. Each test fails on its plant
// (docs/architecture/design/skills-decision-model-s8.md).

// readFixture is a skill with a reference beside it.
func readFixture(t *testing.T) (string, []registry.SkillEntry) {
	t.Helper()
	root, rows := skillFixture(t, map[string]string{"alpha": "PROCEDURE-ALPHA\n"})
	if err := os.MkdirAll(filepath.Join(root, "alpha", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "alpha", "references", "notes.md"), []byte("THE NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, rows
}

func TestSkillReadVerb(t *testing.T) {
	root, rows := readFixture(t)
	tool := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: withSkillList(nil, func(string) []registry.SkillEntry { return rows }, func(string) handskills.LoadRoots { return underRoot(root) }, "s")}, SessionID: "s"})
	for _, cmd := range []string{`karta skill read alpha references/notes.md`, `karta skill read --json {"name":"alpha","path":"references/notes.md"}`} {
		r := tool.Exec(context.Background(), toolArgs(cmd))
		if r.Err != nil || r.ExecutedAs != "skill_read" || !strings.Contains(r.Output, "THE NOTES") {
			t.Fatalf("%q reads the file under skill_read:\n%+v", cmd, r)
		}
	}
	if r := tool.Exec(context.Background(), toolArgs("karta skill read alpha")); !strings.HasPrefix(r.Output, "["+CodeInvalidInput+"]") {
		t.Fatalf("exactly two words, or --json:\n%s", r.Output)
	}
	if help := tool.Exec(context.Background(), toolArgs("karta help")); !strings.Contains(help.Output, "karta skill read NAME PATH") {
		t.Fatalf("karta help lists the verb:\n%s", help.Output)
	}
	if one := tool.Exec(context.Background(), toolArgs("karta help skill read")); !strings.Contains(one.Output, "Example: karta skill read") || !strings.Contains(one.Output, "NAME PATH") {
		t.Fatalf("the verb's help carries its usage and an example:\n%s", one.Output)
	}
	// unmounted: refused as not offered, never silently a load
	bare := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: withSkillList(nil, func(string) []registry.SkillEntry { return rows }, nil, "s")}, SessionID: "s"})
	if r := bare.Exec(context.Background(), toolArgs("karta skill read alpha references/notes.md")); !strings.HasPrefix(r.Output, "["+CodeNotOffered+"]") {
		t.Fatalf("without roots the read is not offered:\n%s", r.Output)
	}
	// the 4 KiB whole-review rule covers reads: a long file with a matching hook is refused
	bigRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bigRoot, "alpha", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bigRoot, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bigRoot, "alpha", "SKILL.md"), []byte("---\nname: alpha\ndescription: The alpha procedure\n---\n\nPROCEDURE-ALPHA\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bigRoot, "alpha", "references", "long.md"), []byte(strings.Repeat("line\n", 2000)), 0o644); err != nil {
		t.Fatal(err)
	}
	bigRows, bigErrs := registry.ScanSkillDir(bigRoot, "user")
	if len(bigErrs) > 0 {
		t.Fatal(bigErrs)
	}
	ran := decidingRunner{byEvent: map[domain.HookEventName]domain.HookDecision{
		domain.HookPreToolUse:  {Action: domain.HookAllow, Context: map[string]any{"hooks": []string{"guard"}}},
		domain.HookPostToolUse: {Action: domain.HookAllow, Context: map[string]any{"hooks": []string{"guard"}}},
	}}
	long := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: withSkillList(nil, func(string) []registry.SkillEntry { return bigRows }, func(string) handskills.LoadRoots { return underRoot(bigRoot) }, "s")}, Hooks: ran, SessionID: "s"})
	if r := long.Exec(context.Background(), toolArgs("karta skill read alpha references/long.md")); !strings.HasPrefix(r.Output, "["+CodeDenied+"] refused:") || strings.Contains(r.Output, "line\nline") {
		t.Fatalf("a long read with a matching hook is refused whole:\n%s", r.Output[:min(200, len(r.Output))])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
