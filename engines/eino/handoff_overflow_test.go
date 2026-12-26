package eino

import (
	"strings"
	"testing"

	"zbot/shard/engine/compaction"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestCompleteHandoffOverflowStopsWithoutRepeatingChild(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			sid := "handoff-overflow-" + loop
			toolName, args := "delegate_researcher", `{"task":"child-task"}`
			if loop == LoopLegacy {
				toolName, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				sid:          {{toolCall: toolName, args: args}, {content: "should not run"}},
				"child-task": {{content: strings.Repeat("required evidence ", 3000)}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			a.mcpAdmission = func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() }
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
			summarizer := &faithfulCappedSummarizer{}
			a.SetCompactorFactory(func(_, _ string) domain.Compactor { return &compaction.Service{Summarizer: summarizer} })
			a.SetRunOptions(RunOptions{SummarizeAt: 1, InputBudget: fixedBudget(func(_, _ string) int { return 4000 })})
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			gen.mu.Lock()
			rootCalls, childCalls := 0, 0
			for _, call := range gen.calls {
				for _, msg := range call {
					if msg.Role == "user" && msg.Content == sid {
						rootCalls++
						break
					}
					if msg.Role == "user" && msg.Content == "child-task" {
						childCalls++
						break
					}
				}
			}
			gen.mu.Unlock()
			if rootCalls != 1 || childCalls != 1 {
				t.Fatalf("unexpected calls: root=%d child=%d", rootCalls, childCalls)
			}
			if summarizer.calls != 0 {
				t.Fatal("complete handoff was sent to the summarizer")
			}
			found := false
			for _, event := range events {
				if strings.Contains(event.Text, "larger context") && strings.Contains(event.Text, "narrow") {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing actionable context overflow: %+v", events)
			}
		})
	}
}
