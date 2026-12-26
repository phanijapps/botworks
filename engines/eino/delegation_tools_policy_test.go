package eino

import (
	"reflect"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestDelegationToolAllowlistComposition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		parent, child, want []string
	}{
		{"open", nil, nil, nil},
		{"inherit", []string{"search"}, nil, []string{"search"}},
		{"child narrows", nil, []string{"search"}, []string{"search"}},
		{"intersect", []string{"search", "read"}, []string{"shell", "read"}, []string{"read"}},
		{"disjoint stays closed", []string{"search"}, []string{"shell"}, []string{}},
		{"closed parent stays closed", []string{}, nil, []string{}},
		{"closed child stays closed", nil, []string{}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := narrowToolAllowlist(tc.parent, tc.child); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v; want %#v", got, tc.want)
			}
		})
	}
}

func TestDelegationInheritsAllowedMCPTool(t *testing.T) {
	t.Parallel()
	snap := agentSnap()
	snap.Agents["planner"] = registry.AgentSpec{Name: "planner", Description: "Plans work.", MaxDepth: 1, Tools: []string{"mcp_search"}}
	child := snap.Agents["researcher"]
	child.Tools = nil
	snap.Agents["researcher"] = child
	gen := &toolsGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"tool-inheritance": {{toolCall: "delegate_researcher", args: `{"task":"child-task search"}`}, {content: "done"}},
		"child-task":       {{toolCall: "mcp_search", args: `{}`}, {content: "evidence"}},
	}}}
	a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
	a.mcpTools = func() []domain.Tool {
		return []domain.Tool{namedTool{"mcp_search", "source"}, namedTool{"mcp_other", "unexpected"}}
	}
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "tool-inheritance", Goal: "tool-inheritance goal", Agent: "planner", Model: "prov/m1"}))
	found := false
	for _, ev := range events {
		if ev.Agent == "researcher" && ev.ToolCall != nil && ev.ToolCall.Tool == "mcp_search" {
			found = true
		}
	}
	if !found || len(gen.tools) < 3 {
		t.Fatalf("child did not call inherited search; model calls: %d", len(gen.tools))
	}
	for _, info := range gen.tools[1] {
		if info.Name == "mcp_other" || info.Name == "clock.now" {
			t.Fatalf("child regained excluded tool %s", info.Name)
		}
	}
}
