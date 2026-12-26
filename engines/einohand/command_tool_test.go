package einohand

import (
	"context"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/shellroute"
	"zbot/zh/domain"
)

// fakeHookRunner records every event a hook runner sees.
type fakeHookRunner struct{ seen *[]domain.HookEvent }

func (r fakeHookRunner) Run(_ context.Context, ev domain.HookEvent) (domain.HookDecision, error) {
	*r.seen = append(*r.seen, ev)
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

// TestCommandToolDispatchesUnderInnerName (24): the chat plane's facade
// tool runs a `karta memory recall` command against the plane's capability
// under the INNER name — hooks see it — and names it on the result.
func TestCommandToolDispatchesUnderInnerName(t *testing.T) {
	recall := &fakeTool{name: "memory_recall"}
	var seen []domain.HookEvent
	tool := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: []domain.Tool{recall}}, Hooks: fakeHookRunner{seen: &seen}, SessionID: "chat-default"})
	if tool.Def().Name != ToolName || !strings.Contains(tool.Def().ParamsJSON, `"additionalProperties": false`) {
		t.Fatalf("def = %+v", tool.Def())
	}
	res := tool.Exec(context.Background(), toolArgs(`karta memory recall "the auth decision"`))
	if res.Err != nil || res.ExecutedAs != "memory_recall" || !strings.Contains(res.Output, "ok:memory_recall") {
		t.Fatalf("result = %+v", res)
	}
	if got := recall.calls(); len(got) != 1 || !strings.Contains(got[0], `"query":"the auth decision"`) {
		t.Fatalf("inner args = %v", got)
	}
	if len(seen) != 2 || seen[0].Event != domain.HookPreToolUse || seen[0].ToolName != "memory_recall" || seen[1].Event != domain.HookPostToolUse {
		t.Fatalf("hooks = %+v", seen)
	}
	// refusals the model reads as text, never an error, still named
	for _, tc := range []struct{ cmd, code string }{
		{`karta memory history`, CodeNotOffered}, {`ls -la`, CodeNotOffered}, {`karta; date`, CodeInvalidInput},
		{`karta skill show x`, CodeNotAvailable},
	} {
		r := tool.Exec(context.Background(), toolArgs(tc.cmd))
		if r.Err != nil || !strings.HasPrefix(r.Output, "["+tc.code+"]") || r.ExecutedAs != ToolName {
			t.Errorf("%q → %+v", tc.cmd, r)
		}
	}
	// a real failure of the inner tool is an error, named
	failing := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: []domain.Tool{&fakeTool{name: "memory_recall", fail: true}}}})
	if r := failing.Exec(context.Background(), toolArgs(`karta memory recall x`)); r.Err == nil || r.ExecutedAs != "memory_recall" {
		t.Fatalf("failing inner → %+v", r)
	}
}

func TestDetectedCommandTools(t *testing.T) {
	names := shellroute.Names()
	infos, err := shellToolInfos(t.Context())
	if err != nil || len(infos) != len(names) {
		t.Fatalf("model tools: %v %v", infos, err)
	}
	recall := &fakeTool{name: "memory_recall"}
	tools := NewCommandTools(CommandToolOptions{Tools: fakeProvider{tools: []domain.Tool{recall}}})
	for i, name := range names {
		if infos[i].Name != name || tools[i].Def().Name != name {
			t.Fatalf("route %s was not offered consistently", name)
		}
		res := tools[i].Exec(t.Context(), toolArgs("karta memory recall example"))
		if res.Err != nil || res.ExecutedAs != "memory_recall" {
			t.Fatalf("%s mediation: %+v", name, res)
		}
	}
}
