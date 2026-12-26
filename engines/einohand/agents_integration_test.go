package einohand

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

type ctxShellTool struct {
	fn func(ctx context.Context, args string) domain.Result
}

func (c ctxShellTool) Name() string { return ShellInner }
func (c ctxShellTool) Def() domain.Def {
	return domain.Def{Name: ShellInner, Description: "run shell", ParamsJSON: `{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`}
}
func (c ctxShellTool) Exec(ctx context.Context, args string) domain.Result { return c.fn(ctx, args) }

type mcpStubTool struct {
	def domain.Def
}

func (s mcpStubTool) Name() string                               { return s.def.Name }
func (s mcpStubTool) Def() domain.Def                            { return s.def }
func (s mcpStubTool) Exec(context.Context, string) domain.Result { return domain.Result{Output: "ok"} }

type staticToolList []domain.Tool

func (s staticToolList) Tools() []domain.Tool { return s }

func TestAgentDollarCommandWorkspaceAndKartaAgentVerbs(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	folder := t.TempDir()
	var seenWorkDir string
	shell := ctxShellTool{
		fn: func(ctx context.Context, _ string) domain.Result {
			seenWorkDir, _ = domain.WorkDirFrom(ctx)
			return domain.Result{Output: "ran in " + seenWorkDir}
		},
	}
	mcpGit := mcpStubTool{def: domain.Def{Name: "mcp_github_prs", Description: "List PRs.", ParamsJSON: `{"type":"object","properties":{"repo":{"type":"string"}}}`}}
	mcpOther := mcpStubTool{def: domain.Def{Name: "mcp_slack_send", Description: "Send message."}}

	snap := registry.Snapshot{Agents: map[string]registry.AgentSpec{
		"coder": {
			Name:        "coder",
			DisplayName: "Coder",
			Description: "Writes code for the release ward",
			Type:        registry.AgentWard, Ward: "release",
			MCPs:         []string{"github"},
			MaxSteps:     4,
			SystemPrompt: "You are the coder agent.",
		},
	}}

	fm := &fakeModel{
		script: []scriptStep{
			{calls: []schema.ToolCall{{ID: "c1", Function: schema.FunctionCall{Name: ToolName, Arguments: `{"command":"pwd","description":"check agent folder"}`}}}},
			{calls: []schema.ToolCall{{ID: "c2", Function: schema.FunctionCall{Name: ToolName, Arguments: `{"command":"karta agent show coder","description":"inspect coder"}`}}}},
			{calls: []schema.ToolCall{{ID: "c3", Function: schema.FunctionCall{Name: ToolName, Arguments: `{"command":"karta mcp list","description":"list mcp servers"}`}}}},
			{calls: []schema.ToolCall{{ID: "c4", Function: schema.FunctionCall{Name: ToolName, Arguments: `{"command":"karta mcp describe github prs","description":"describe github prs"}`}}}},
			{text: "All checks passed."},
		},
	}
	eng := New(Deps{
		Providers: fakeProviders{},
		Store:     st,
		Tools:     staticToolList{shell, mcpGit, mcpOther},
		Snapshot:  func() registry.Snapshot { return snap },
		RunDir:    func(string) string { return folder },
		NewModel: func(context.Context, providers.Provider, string, string) (model.ToolCallingChatModel, error) {
			return fm, nil
		},
	})

	ch, err := eng.RunGoal(t.Context(), domain.GoalRequest{
		SessionID: "s-agent-dollar",
		Goal:      "$coder verify workspace and tools",
		Model:     "fake/m",
	})
	if err != nil {
		t.Fatalf("RunGoal($coder): %v", err)
	}
	for range ch {
	}

	if seenWorkDir != "" {
		t.Fatalf("ward agent should not override the run directory with a folder: %q", seenWorkDir)
	}
	rows, err := st.Replay("s-agent-dollar", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, r := range rows {
		if r.Role == "tool" {
			joined += "\n" + r.Content
		}
	}
	if !strings.Contains(joined, "Workspace: ward:release") {
		t.Fatalf("karta agent show output missing workspace:\n%s", joined)
	}
	if !strings.Contains(joined, "github (1 tools)") || strings.Contains(joined, "slack") {
		t.Fatalf("karta mcp list should honor agent MCPs allowlist (github only, no slack):\n%s", joined)
	}
	if !strings.Contains(joined, `"repo"`) {
		t.Fatalf("karta mcp describe output missing schema:\n%s", joined)
	}
	// Verify tool_call event persisted under canonical `tool_call` key.
	evts, err := st.Events("s-agent-dollar", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundTC := false
	for _, ev := range evts {
		if ev.Kind == string(domain.EventToolCall) {
			var p map[string]any
			if json.Unmarshal([]byte(ev.Payload), &p) == nil && p["tool_call"] != nil {
				foundTC = true
				break
			}
		}
	}
	if !foundTC {
		t.Fatal("expected durable tool_call event with canonical 'tool_call' payload key")
	}
}

func TestAgentMaxParallelClampsToDaemonCeiling(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "clamp.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	eng := New(Deps{
		Providers:  fakeProviders{},
		Store:      st,
		Snapshot:   func() registry.Snapshot { return registry.Snapshot{} },
		Delegation: Delegation{MaxDepth: 1, MaxChildren: 2},
	})
	d := eng.delegatorFor(&liveRun{}, runScope{}, driveInput{req: resolvedRequest{maxParallel: 10}})
	if d == nil || d.maxChildren() != 2 {
		t.Fatalf("agent max_parallel=10 must clamp to daemon ceiling 2, got %v", d)
	}
	dLower := eng.delegatorFor(&liveRun{}, runScope{}, driveInput{req: resolvedRequest{maxParallel: 1}})
	if dLower == nil || dLower.maxChildren() != 1 {
		t.Fatalf("agent max_parallel=1 below ceiling 2 must keep 1, got %v", dLower)
	}
}
