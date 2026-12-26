package eino

import (
	"context"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

type removeFirstHandoffHook struct {
	*scriptedGen
	enabled *atomic.Bool
}

func (g *removeFirstHandoffHook) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	for _, msg := range messages {
		if msg.Role == schema.Tool && strings.Contains(msg.Content, "FIRST-WRITEUP") {
			g.enabled.Store(false)
		}
	}
	return g.scriptedGen.Generate(ctx, messages, opts...)
}

func TestReplayRestoresEarlierUnselectedHandoffProof(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "prior-proof-" + loop
			name, first, second := "delegate_researcher", `{"task":"first-task"}`, `{"task":"second-task"}`
			if loop == LoopLegacy {
				name, first, second = dispatchDelegateTool, `{"agent":"researcher","task":"first-task"}`, `{"agent":"researcher","task":"second-task"}`
			}
			var enabled atomic.Bool
			enabled.Store(true)
			snapshot := func() registry.Snapshot {
				snap := agentSnap()
				if enabled.Load() {
					snap.Hooks = map[string]registry.HookSpec{"review": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^delegate_`), Command: "exit 0"}}
				}
				return snap
			}
			g := &removeFirstHandoffHook{enabled: &enabled, scriptedGen: &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: name, args: first}, {toolCall: name, args: second}, {content: "done"}},
				"first-task": {{content: "FIRST-WRITEUP"}}, "second-task": {{content: "SECOND-WRITEUP"}},
			}}}}
			a := newADKDelegating(t, g, snapshot)
			a.hooks = &hooks.Runner{Snapshot: snapshot}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			g.mu.Lock()
			before := len(g.calls)
			g.mu.Unlock()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			g.mu.Lock()
			found := false
			for _, call := range g.calls[before:] {
				for _, msg := range call {
					if msg.Role == schema.Tool && msg.ToolName == name && msg.Content == "SECOND-WRITEUP" {
						found = true
					}
				}
			}
			g.mu.Unlock()
			if !found {
				t.Fatal("continuation did not restore the prior unselected proof and selected write-up")
			}
		})
	}
}
