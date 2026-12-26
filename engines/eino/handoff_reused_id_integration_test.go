package eino

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

type reusedDelegationIDGenerator struct{ *scriptedGen }

func (g *reusedDelegationIDGenerator) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	result, err := g.scriptedGen.Generate(ctx, msgs, opts...)
	if result != nil {
		for i := range result.ToolCalls {
			if strings.HasPrefix(result.ToolCalls[i].Function.Name, "delegate_") {
				result.ToolCalls[i].ID = "reused-delegation-call"
			}
		}
	}
	return result, err
}

func TestSequentialDelegationsWithReusedCallIDKeepBothWriteups(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			name, first, second := "delegate_researcher", `{"task":"first-child"}`, `{"task":"second-child"}`
			if loop == LoopLegacy {
				name, first, second = dispatchDelegateTool, `{"agent":"researcher","task":"first-child"}`, `{"agent":"researcher","task":"second-child"}`
			}
			sid := "reused-handoff-" + loop
			gen := &reusedDelegationIDGenerator{&scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:            {{toolCall: name, args: first}, {toolCall: name, args: second}, {content: "done"}},
				"first-child":  {{content: strings.Repeat("first evidence ", 600) + "FIRST-TAIL"}},
				"second-child": {{content: strings.Repeat("second evidence ", 600) + "SECOND-TAIL"}},
			}}}}
			a := newADKDelegating(t, gen, agentSnap)
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			defer gen.mu.Unlock()
			for _, call := range gen.calls {
				var results []*schema.Message
				for _, msg := range call {
					if msg.Role == "tool" && msg.ToolName == name {
						results = append(results, msg)
					}
				}
				if len(results) == 2 && results[0].ToolCallID == "reused-delegation-call" && results[1].ToolCallID == "reused-delegation-call" &&
					strings.Contains(results[0].Content, "FIRST-TAIL") && !strings.Contains(results[0].Content, "SECOND-TAIL") &&
					strings.Contains(results[1].Content, "SECOND-TAIL") && !strings.Contains(results[1].Content, "FIRST-TAIL") {
					return
				}
			}
			t.Fatalf("parent did not receive both exact write-ups; events=%d", len(events))
		})
	}
}
