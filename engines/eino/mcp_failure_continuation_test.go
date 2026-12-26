package eino

import (
	"context"
	"errors"
	"strings"
	"testing"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// failingMCPTool is a child MCP tool whose call fails: the engine records the
// fixed, non-source failure text for it.
type failingMCPTool struct{ origin *domain.MCPOrigin }

func (failingMCPTool) Def() domain.Def {
	return domain.Def{Name: "mcp_identity_search", Description: "failing fixture", ParamsJSON: `{"type":"object"}`}
}

func (t failingMCPTool) Exec(context.Context, string) domain.Result {
	return domain.Result{Err: errors.New("search unavailable"), MCPOrigin: t.origin}
}

// A child whose MCP tool failed must not make the session unresumable. A fixed
// failure carries no server content, so it is not a provenance gap; the
// continuation used to refuse with "earlier delegated MCP research without
// authorization provenance cannot be reauthorized" for any unrecorded child
// MCP row, failed or not.
func TestFailedChildMCPResultDoesNotBlockContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"mcp_identity_search"}, false
			snap.Agents["researcher"] = spec
			call := fakeGenStep{toolCall: "delegate_researcher", args: `{"task":"search child"}`}
			if loop == LoopLegacy {
				call = fakeGenStep{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"search child"}`}
			}
			origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("a", 64)}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"parent goal":  {call, {content: "first answer"}},
				"search child": {{toolCall: "mcp_identity_search", args: `{}`}, {content: "child done"}},
				"continue":     {{content: "continued"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.SetMCPTools(func() []domain.Tool { return []domain.Tool{failingMCPTool{origin: origin}} })
			sid := "failed-mcp-" + loop
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "parent goal", Model: "prov/m1"}))
			if !completed(first) {
				t.Fatalf("first run failed: %+v", first)
			}
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			for _, ev := range second {
				if strings.Contains(ev.Text, "cannot be reauthorized") {
					t.Fatalf("a failed MCP result blocked the continuation: %s", ev.Text)
				}
			}
			if !completed(second) {
				t.Fatalf("continuation failed: %+v", second)
			}
		})
	}
}
