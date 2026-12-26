package boot

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand"
	hookslib "zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// S2a — the pick's allowance and its hooks. Each test fails on its plant
// (docs/architecture/design/skills-decision-model-s2.md).

// queueCompleter answers from a queue, in order.
type queueCompleter struct{ responses []providers.ChatResponse }

func (q *queueCompleter) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	if len(q.responses) == 0 {
		return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: "done"}, FinishReason: "stop"}, nil
	}
	r := q.responses[0]
	q.responses = q.responses[1:]
	return r, nil
}

func pickFixture(t *testing.T) (home string, reg *registry.Registry, rows func() []registry.SkillEntry, roots handskills.LoadRoots) {
	t.Helper()
	home = t.TempDir()
	for _, n := range []string{"alpha", "beta", "gamma", "delta"} {
		skillFile(t, filepath.Join(home, "skills", n, "SKILL.md"), n, "BODY OF "+strings.ToUpper(n)+"\n", false)
	}
	reg = registry.New()
	reg.LoadAll(registry.Dirs{Skills: filepath.Join(home, "skills")})
	rows = func() []registry.SkillEntry {
		r, errs := registry.ScanSkillDir(filepath.Join(home, "skills"), "user", "")
		if len(errs) > 0 {
			t.Fatalf("scan: %v", errs)
		}
		return r
	}
	return home, reg, rows, skillRootsFor(home, reg, nil)
}

func mustPick(t *testing.T, rows func() []registry.SkillEntry, roots handskills.LoadRoots, name string) *handskills.PreparedPick {
	t.Helper()
	p, err := handskills.PreparePick(rows(), roots, name, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPickSharesTheExchangeAllowance: a pick is one of the exchange's three
// loads — the verb may load two more and refuses the third — and the next
// send starts clean, though the loader instance is the same one.
func TestPickSharesTheExchangeAllowance(t *testing.T) {
	home, reg, rows, roots := pickFixture(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	bus := eventbus.New()
	fc := &queueCompleter{}
	svc := chat.New(db, func(string) (providers.Provider, error) { return providers.Provider{Name: "p"}, nil },
		func(context.Context, providers.Provider) (string, error) { return "tok", nil }, fc, staticProvider{}, bus, nil)
	svc.SetPromptComposer(func(context.Context, string) (chat.ComposedPrompt, error) {
		return chat.ComposedPrompt{System: "<role>Karta.</role>"}, nil
	})
	svc.SetSkillPicker(func(_ context.Context, _ string, name, hash string) (*handskills.PreparedPick, error) {
		p, err := handskills.PreparePick(rows(), roots, name, hash)
		if err != nil {
			return nil, &chat.SkillRefusal{Reason: err.Error()}
		}
		return p, nil
	})
	plane := quickChatSkillTools(home, reg, nil, "default")
	cmd := einohand.NewCommandTools(einohand.CommandToolOptions{Tools: staticProvider{plane}, Hooks: &hookslib.Runner{Snapshot: reg.Snapshot}, Store: db, Bus: bus, SessionID: "default", Description: "Run a command"})
	svc.SetExtraTools(func() []domain.Tool { return cmd })
	shell := cmd[0].Def().Name
	load := func(name string) providers.ChatResponse {
		args, _ := json.Marshal(map[string]string{"command": "karta skill load " + name, "description": "load " + name})
		r := providers.ChatResponse{FinishReason: "tool_calls"}
		r.Message.Role = "assistant"
		r.Message.ToolCalls = []providers.ChatToolCall{{ID: "call_" + name, Type: "function"}}
		r.Message.ToolCalls[0].Function.Name = shell
		r.Message.ToolCalls[0].Function.Arguments = string(args)
		return r
	}
	text := func(content string) providers.ChatResponse {
		return providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: content}, FinishReason: "stop"}
	}
	toolRows := func() []string {
		out, _ := db.Replay("default", 0, 100)
		var rows []string
		for _, r := range out {
			if r.Role == "tool" {
				rows = append(rows, r.Content)
			}
		}
		return rows
	}
	// a pick, then the verb loads beta, gamma and delta: the third is refused
	fc.responses = []providers.ChatResponse{load("beta"), load("gamma"), load("delta"), text("done")}
	if out := svc.SendIn(context.Background(), "default", "use alpha", "p", "m", chat.WithPreparedPick(mustPick(t, rows, roots, "alpha"))); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	got := toolRows()
	if len(got) != 3 || !strings.Contains(got[0], "BODY OF BETA") || !strings.Contains(got[1], "BODY OF GAMMA") || !strings.Contains(got[2], "this exchange has loaded 3 of its 3 skills") {
		t.Fatalf("the pick is one of three: the verb loads two more and refuses the third:\n%s", strings.Join(got, "\n---\n"))
	}
	// the next send starts clean, on the same loader
	fc.responses = []providers.ChatResponse{load("beta"), load("gamma"), load("delta"), text("done too")}
	if out := svc.SendIn(context.Background(), "default", "load three", "p", "m"); out.Err != nil {
		t.Fatalf("second send: %v", out.Err)
	}
	all := toolRows()
	if len(all) != 6 || strings.Contains(strings.Join(all[3:], "\n"), "[not_available]") {
		t.Fatalf("a new exchange has its own allowance:\n%s", strings.Join(all[3:], "\n---\n"))
	}
}

// TestReviewPickRunsTheHooks: a pick runs the hooks a load runs — a pre-tool
// block and a post-tool block refuse it with the reason; an envelope longer
// than a hook reviews is refused when a hook matched or the runner cannot
// say, and delivered when none did. Every decision is on the Timeline.
func TestReviewPickRunsTheHooks(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	bus := eventbus.New()
	runner := func(specs map[string]registry.HookSpec, roster bool) *hookslib.Runner {
		if !roster {
			return &hookslib.Runner{} // no roster: every Run fails
		}
		return &hookslib.Runner{Snapshot: func() registry.Snapshot { return registry.Snapshot{Hooks: specs} }}
	}
	short := &handskills.PreparedPick{Name: "alpha", Source: "user", Body: []byte("one step\n")}
	long := &handskills.PreparedPick{Name: "alpha", Source: "user", Body: []byte(strings.Repeat("step\n", 1200))}
	decisions := func(session string) []string {
		ev, _ := db.Events(session, "", 100)
		var out []string
		for _, e := range ev {
			if e.Kind == string(domain.EventHookDecision) {
				out = append(out, e.Payload)
			}
		}
		return out
	}
	cases := []struct {
		name, want string
		specs      map[string]registry.HookSpec
		roster     bool
		pick       *handskills.PreparedPick
		wantEvents int
	}{
		{"a pre-tool block refuses with the hook's reason", "blocked by a hook", map[string]registry.HookSpec{"no": {Event: domain.HookPreToolUse, Command: "echo no skills here; exit 2"}}, true, short, 1},
		{"a post-tool block refuses", "not approved by a post-tool hook", map[string]registry.HookSpec{"see": {Event: domain.HookPostToolUse, Command: "exit 2"}}, true, short, 2},
		{"a long envelope with a hook that matched is refused", "over the 4096 a post-tool hook may review", map[string]registry.HookSpec{"see": {Event: domain.HookPostToolUse, Command: "exit 0"}}, true, long, 2},
		{"a long envelope with no hook matched is delivered", "", map[string]registry.HookSpec{}, true, long, 2},
		{"a long envelope with a runner that cannot say is refused", "could not be reviewed", nil, false, long, 2},
		{"a short envelope with a runner that cannot say is delivered, with a warning", "", nil, false, short, 2},
	}
	for i, c := range cases {
		session := "pick-" + string(rune('a'+i))
		err := reviewPick(context.Background(), db, bus, session, runner(c.specs, c.roster), c.pick)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: delivered, got %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: want a refusal containing %q, got %v", c.name, c.want, err)
		}
		var refusal *chat.SkillRefusal
		if c.want != "" && !errors.As(err, &refusal) {
			t.Errorf("%s: the refusal is typed, got %T", c.name, err)
		}
		if got := len(decisions(session)); got != c.wantEvents {
			t.Errorf("%s: %d hook decisions on the Timeline, want %d:\n%s", c.name, got, c.wantEvents, strings.Join(decisions(session), "\n"))
		}
	}
}
