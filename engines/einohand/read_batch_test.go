package einohand

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/agents"
	"zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

func TestReadBatchEligibility(t *testing.T) {
	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{"worker": {Name: "worker", SystemPrompt: "private instructions"}}}
	roster := func() registry.Snapshot { return snap }
	inv := []domain.Tool{agents.NewListTool(roster), agents.NewShowTool(roster), &fakeTool{name: ShellInner}}
	e := New(Deps{})
	rc := runScope{sessionID: "session", losses: &lossLog{}}
	runner := &hooks.Runner{Snapshot: roster}
	for _, cmd := range []string{"karta agent show worker", "karta agent list"} {
		run := e.prepareBashRead(rc, inv, runner, ToolName, toolArgs(cmd))
		if run == nil {
			t.Fatal("production read ineligible", cmd)
		}
		res := run(t.Context())
		if res.err != "" || !strings.Contains(res.output, "worker") {
			t.Fatal(res)
		}
	}
	for _, cmd := range []string{"echo 'karta agent list'", "karta agent show --help", "karta agent show worker; echo x", "karta agent list extra", "karta memory remember --json {}", "karta ward write note --json {}", "karta attachment open id", "karta delegate wait child", "karta unknown"} {
		if e.prepareBashRead(rc, inv, runner, ToolName, toolArgs(cmd)) != nil {
			t.Fatal("unsafe overlap", cmd)
		}
	}
	if e.prepareBashRead(rc, inv, nil, "unknown", toolArgs("karta agent list")) != nil || e.prepareBashRead(rc, inv[:0], nil, ToolName, toolArgs("karta agent list")) != nil ||
		e.prepareBashRead(rc, []domain.Tool{&fakeTool{name: AgentListName}}, nil, ToolName, toolArgs("karta agent list")) != nil {
		t.Fatal("missing authorization")
	}
	snap.Hooks = map[string]registry.HookSpec{"deny": {Event: domain.HookPreToolUse}}
	if e.prepareBashRead(rc, inv, runner, ToolName, toolArgs("karta agent list")) != nil {
		t.Fatal("active hook bypassed")
	}
}

func TestReadBatchAttachmentScope(t *testing.T) {
	h := newHarness(t)
	home := t.TempDir()
	info, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}
	facade := NewCommandTool(CommandToolOptions{SessionID: "one", Store: h.st, RunDir: func(id string) string { return filepath.Join(home, id) }, AttachmentHome: info})
	reader := facade.(domain.IndependentReader)
	run := reader.PrepareRead(toolArgs("karta attachment list"))
	if run == nil || reader.PrepareRead(toolArgs("karta attachment open a")) != nil {
		t.Fatal("attachment classification")
	}
	if _, err := h.st.EnsureSession("one", "chat"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		res := run(domain.WithRunScope(t.Context(), domain.RunScope{SessionID: id}))
		if (res.Err == nil) != (id == "one") {
			t.Fatal(res)
		}
	}
}

func TestReadBatchSessionBudgets(t *testing.T) {
	h := newHarness(t)
	h.perRun = &scriptQueue{}
	for range 2 {
		var first scriptStep
		for i := range 4 {
			first.calls = append(first.calls, toolStep(fmt.Sprint(i), "karta agent list").calls[0])
		}
		h.perRun.queue = append(h.perRun.queue, []scriptStep{first, {text: "unexpected"}})
		h.tools = []domain.Tool{agents.NewListTool(func() registry.Snapshot {
			return registry.Snapshot{Agents: map[string]registry.AgentSpec{"worker": {Name: "worker"}}}
		})}
	}
	e := h.start()
	var runs []<-chan domain.TimelineEvent
	for _, id := range []string{"alpha", "beta"} {
		ch, err := e.RunGoal(t.Context(), domain.GoalRequest{SessionID: id, Goal: "test", Model: "fake/m", Budget: domain.GoalExecutionBudget{MaxModelCalls: 1}})
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, ch)
	}
	for i, ch := range runs {
		id := []string{"alpha", "beta"}[i]
		events := drain(t, ch)
		calls := byKind(events, domain.EventToolCall)
		if len(calls) != 4 {
			t.Fatal("wrong number of reads")
		}
		for _, ev := range calls {
			if ev.SessionID != id || ev.ExecutionID != "exec-root-"+id {
				t.Fatal("cross-session read")
			}
		}
		status, failure, err := h.st.ExecutionResult("exec-root-" + id)
		if err != nil || status != "failed" || !strings.Contains(failure, "model call limit") {
			t.Fatal(status, failure, err)
		}
	}
}

func TestReadBatchHookDenial(t *testing.T) {
	h := newHarness(t)
	h.hooks = &fakeHooks{decisions: map[string]domain.HookDecision{AgentListName: {Action: domain.HookBlock, Reason: "denied"}}}
	h.tools = []domain.Tool{agents.NewListTool(func() registry.Snapshot { return registry.Snapshot{} })}
	var first scriptStep
	for i := range 4 {
		first.calls = append(first.calls, toolStep(fmt.Sprint(i), "karta agent list").calls[0])
	}
	h.model.script = []scriptStep{first, {text: "answer"}}
	ch, err := h.run(t.Context(), "question")
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	tools := byKind(events, domain.EventToolCall)
	if len(tools) != 4 {
		t.Fatal("missing refusals")
	}
	for _, ev := range tools {
		if ev.ToolCall.Error != CodeDenied {
			t.Fatal("hook bypassed")
		}
	}
}
