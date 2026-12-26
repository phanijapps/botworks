package eino

import (
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestNestedDelegateCannotRegainExcludedMCPTool(t *testing.T) {
	t.Parallel()
	snap := agentSnap()
	planner := snap.Agents["planner"]
	planner.MaxDepth = 2
	snap.Agents["planner"] = planner
	snap.Agents["orchestrator"] = registry.AgentSpec{Name: "orchestrator", Description: "Dispatches work.", MaxDepth: 2, Tools: []string{"mcp_search"}}
	child := snap.Agents["researcher"]
	child.Tools = []string{"mcp_private"}
	snap.Agents["researcher"] = child
	gen := &toolsGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"nested-policy": {{toolCall: "delegate_planner", args: `{"task":"plan-task run"}`}, {content: "done"}},
		"plan-task":     {{toolCall: "delegate_researcher", args: `{"task":"child-task run"}`}, {content: "plan complete"}},
		"child-task":    {{content: "work complete"}},
	}}}
	a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
	a.depthCap = 2
	a.mcpTools = func() []domain.Tool {
		return []domain.Tool{namedTool{"mcp_search", "source"}, namedTool{"mcp_private", "never"}}
	}
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "nested-policy", Goal: "nested-policy goal", Agent: "orchestrator", Model: "prov/m1"}))
	if len(gen.tools) != 5 {
		t.Fatalf("expected both delegates to start, got %d model calls", len(gen.tools))
	}
	for _, info := range gen.tools[2] {
		if info.Name == "mcp_private" {
			t.Fatal("nested child regained a private tool excluded by the root")
		}
	}
}
