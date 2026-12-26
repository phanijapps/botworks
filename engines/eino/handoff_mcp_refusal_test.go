package eino

import (
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestMCPRefusalKeepsCompleteHandoff(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, phase := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			for _, owner := range []string{"root", "child"} {
				t.Run(loop+"/"+string(phase)+"/"+owner, func(t *testing.T) {
					var calls atomic.Int32
					origin := &domain.MCPOrigin{Server: "web", Tool: "search", ExternalName: "mcp_identity_search", Generation: strings.Repeat("a", 64)}
					name, args := "delegate_researcher", `{"task":"child-task"}`
					if loop == LoopLegacy {
						name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
					}
					snap := agentSnap()
					researcher := snap.Agents["researcher"]
					researcher.Tools = []string{"mcp_identity_search"}
					snap.Agents["researcher"] = researcher
					snap.Hooks = map[string]registry.HookSpec{"deny-mcp": {Event: phase, Matcher: regexp.MustCompile(`^mcp_identity_search$`), Command: "exit 2", Path: t.TempDir() + "/hook.yaml"}}
					mcp := fakeGenStep{toolCall: "mcp_identity_search", args: `{}`}
					rootSteps := []fakeGenStep{{toolCall: name, args: args}, {content: "done"}}
					childSteps := []fakeGenStep{{content: strings.Repeat("evidence ", 1000) + "MCP-REFUSAL-TAIL"}}
					if owner == "root" {
						rootSteps = append([]fakeGenStep{mcp}, rootSteps...)
					} else {
						childSteps = append([]fakeGenStep{mcp}, childSteps...)
					}
					gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"root-task": rootSteps, "child-task": childSteps}}}
					a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
					a.SetMCPTools(func() []domain.Tool {
						return []domain.Tool{identityMCPTool{origin: origin, after: func() { calls.Add(1) }}}
					})
					a.SetHookRunner(&hooks.Runner{Snapshot: func() registry.Snapshot { return snap }})
					a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
					a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snap) })
					if err := a.SetLoop(loop); err != nil {
						t.Fatal(err)
					}
					events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "mcp-refusal-" + loop + owner, Goal: "root-task", Model: "prov/m1"}))
					want := int32(1)
					if phase == domain.HookPreToolUse {
						want = 0
					}
					if calls.Load() != want {
						t.Fatalf("MCP calls=%d want=%d", calls.Load(), want)
					}
					gen.mu.Lock()
					defer gen.mu.Unlock()
					for _, call := range gen.calls {
						for _, msg := range call {
							if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "MCP-REFUSAL-TAIL") {
								if strings.Contains(msg.Content, "protected MCP source") {
									t.Fatal("denied MCP source reached parent")
								}
								return
							}
						}
					}
					var texts []string
					for _, event := range events {
						if event.Text != "" {
							texts = append(texts, event.Text)
						}
					}
					t.Fatalf("complete handoff unavailable: %v", texts)
				})
			}
		}
	}
}
