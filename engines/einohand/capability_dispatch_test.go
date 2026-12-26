package einohand

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// TestEinohandInnerPolicy: a verb executes under its INNER name — hooks
// match it, the allowlist and the local-only rule gate it, the record and
// the event carry it while the assistant row carries `bash`; the builtins
// are never offered; help names only what the run may use.
func TestEinohandInnerPolicy(t *testing.T) {
	t.Run("a hook blocks under the inner name and the tool does not run", func(t *testing.T) {
		remember := &fakeTool{name: "memory_remember"}
		h := newHarness(t,
			scriptStep{calls: []schema.ToolCall{{ID: "r1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta memory remember --json {"kind":"fact","content":"x"}`)}}}},
			scriptStep{text: "done"})
		h.tools = []domain.Tool{remember}
		h.hooks = &fakeHooks{decisions: map[string]domain.HookDecision{"memory_remember": {Action: domain.HookBlock, Reason: "no writes today"}}}
		ch, _ := h.run(context.Background(), "remember")
		var hookEv, toolEv *domain.TimelineEvent
		for ev := range ch {
			if ev.Kind == domain.EventHookDecision && ev.Hook != nil && ev.Hook.Action == domain.HookBlock {
				hookEv = &ev
			}
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
				toolEv = &ev
			}
		}
		if hookEv == nil || !strings.Contains(hookEv.Text, "hook "+string(domain.HookPreToolUse)+" memory_remember: block — no writes today") {
			t.Fatalf("hook event = %+v", hookEv)
		}
		if toolEv == nil || toolEv.ToolCall.Tool != "memory_remember" || !strings.Contains(toolEv.ToolCall.Output, CodeDenied) {
			t.Fatalf("tool event = %+v", toolEv)
		}
		if len(remember.calls()) != 0 {
			t.Fatalf("a blocked tool must not run; calls = %v", remember.calls())
		}
		var pre *domain.HookEvent
		for _, ev := range h.hooks.events() {
			if ev.Event == domain.HookPreToolUse {
				pre = &ev
			}
		}
		if pre == nil || pre.ToolName != "memory_remember" {
			t.Fatalf("the runner never saw a PreToolUse under the inner name: %+v", h.hooks.events())
		}
	})
	t.Run("the allowlist gates a verb and help names only what is allowed", func(t *testing.T) {
		recall, history := &fakeTool{name: "memory_recall"}, &fakeTool{name: "memory_history"}
		h := newHarness(t,
			scriptStep{calls: []schema.ToolCall{{ID: "h1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}},
				{ID: "h2", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta memory history")}}}},
			scriptStep{text: "done"})
		h.tools = []domain.Tool{recall, history, &fakeTool{name: "clock.now"}, &fakeTool{name: "echo"}}
		h.agent = &registry.AgentSpec{Name: "scout", Type: registry.AgentWard, Ward: "work", Tools: []string{"memory_recall"}}
		hooks := &fakeHooks{}
		h.hooks = hooks
		ch, _ := h.run(context.Background(), "list")
		var help, refused string
		for ev := range ch {
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && strings.HasPrefix(ev.ToolCall.Output, "Karta capabilities") {
				help = ev.ToolCall.Output
			}
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && strings.Contains(ev.ToolCall.Output, "["+CodeNotOffered+"]") {
				refused = ev.ToolCall.Output
			}
		}
		if !strings.Contains(help, "karta memory recall") || strings.Contains(help, "history") || strings.Contains(help, "clock") {
			t.Fatalf("help = %q", help)
		}
		if !strings.Contains(refused, CodeNotOffered) || !strings.Contains(refused, "memory_history") {
			t.Fatalf("allowlisted-out verb = %q", refused)
		}
		for _, ev := range hooks.events() {
			if ev.ToolName == "memory_history" || ev.ToolName == "clock.now" {
				t.Fatalf("a hook saw a capability the run lacks: %+v", ev)
			}
		}
	})
	t.Run("local-only drops shared-memory writes before any hook sees them", func(t *testing.T) {
		remember := &fakeTool{name: "memory_remember"}
		h := newHarness(t,
			scriptStep{calls: []schema.ToolCall{{ID: "w", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta memory remember --json {"kind":"fact","content":"x"}`)}}}},
			scriptStep{text: "done"})
		h.tools = []domain.Tool{remember}
		hooks := &fakeHooks{}
		h.hooks = hooks
		h.start()
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "write", Model: "fake/m", LocalOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		var out string
		for ev := range ch {
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
				out = ev.ToolCall.Output
			}
		}
		if !strings.Contains(out, CodeNotOffered) || len(remember.calls()) != 0 {
			t.Fatalf("local-only: output %q, calls %v", out, remember.calls())
		}
		for _, ev := range hooks.events() {
			if ev.ToolName == "memory_remember" {
				t.Fatalf("a hook saw a shared-memory write under local-only: %+v", ev)
			}
		}
	})
	t.Run("the record carries the inner name, the assistant row the wire name", func(t *testing.T) {
		recall := &fakeTool{name: "memory_recall", out: "recall: the auth decision"}
		h := newHarness(t,
			scriptStep{calls: []schema.ToolCall{{ID: "q", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta memory recall "auth"`)}}}},
			scriptStep{text: "done"})
		h.tools = []domain.Tool{recall}
		ch, _ := h.run(context.Background(), "recall")
		for ev := range ch {
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && ev.ToolCall.Tool != "memory_recall" {
				t.Fatalf("event tool = %q, want the inner name", ev.ToolCall.Tool)
			}
		}
		rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
		var intent, tool *string
		for i := range rows {
			r := rows[i]
			if r.Role == "assistant" && r.ToolCalls != "" {
				intent = &r.ToolCalls
			}
			if r.Role == "tool" {
				tool = &r.ToolName
			}
		}
		if intent == nil || !strings.Contains(*intent, `"name":"bash"`) {
			t.Fatalf("assistant intent = %v", *intent)
		}
		if tool == nil || *tool != "memory_recall" {
			t.Fatalf("tool row name = %v", *tool)
		}
		var args map[string]any
		if got := recall.calls(); len(got) != 1 || json.Unmarshal([]byte(got[0]), &args) != nil || args["query"] != "auth" {
			t.Fatalf("inner args = %v", got)
		}
	})
}

func TestAlayaDisabledDropsMemoryToolsAndDistillation(t *testing.T) {
	remember := &fakeTool{name: "memory_remember"}
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{{ID: "w", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta memory remember --json {"kind":"fact","content":"private"}`)}}}},
		scriptStep{text: "done"})
	enabled := false
	h.agent = &registry.AgentSpec{Name: "scout", Type: registry.AgentWard, Ward: "work", AlayaEnabled: &enabled}
	h.tools = []domain.Tool{remember}
	ch, err := h.run(t.Context(), "work privately")
	if err != nil {
		t.Fatal(err)
	}
	var denied bool
	for event := range ch {
		if event.ToolCall != nil && strings.Contains(event.ToolCall.Output, CodeNotOffered) {
			denied = true
		}
	}
	if !denied || len(remember.calls()) != 0 {
		t.Fatalf("Alaya call not denied: refused=%v, calls=%v", denied, remember.calls())
	}
	sessionID := "s-" + t.Name()
	if rows, err := h.st.Replay(sessionID, 0, 20); err != nil || len(rows) == 0 {
		t.Fatalf("no persisted conversation: %v, %v", rows, err)
	}
	if rows, err := h.st.DistillationMessages(t.Context(), sessionID, 20); err != nil || len(rows) != 0 {
		t.Fatalf("opted-out conversation exposed to distillation: %v, %v", rows, err)
	}
}
