package boot

import (
	"fmt"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

func TestProgressStalledAndRecovered(t *testing.T) {
	for _, c := range []turnCase{
		{name: "chat", chat: true, tools: 6, failures: 6, stallAt: 5},
		{name: "agent", tools: 10, failures: 10, alternate: true, stallAt: 5},
		{name: "chat_recovery", chat: true, tools: 5, failures: 3},
		{name: "agent_recovery", tools: 10, failures: 3},
		{name: "agent_compaction", tools: 10, failures: 10, stallAt: 5, size: 12000, repeat: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newTurnFixture(t, c)
			f.seed(t, "fixture")
			f.validate = true
			f.checkRequest = func(messages []providers.ChatMessage, round int) bool {
				var count int
				for _, m := range messages {
					if strings.Contains(m.Content, "progress: ") {
						if m.Role != "system" {
							return false
						}
						count++
					}
				}
				first := 3
				if c.alternate {
					first = 4
				}
				if round == first || round == 5 && c.stallAt > 0 {
					return count == 1
				}
				return count == 0
			}
			var report domain.TurnReport
			ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
			out := f.send(ctx, "fixture")
			f.check(t, "fixture", out)
			events, err := f.db.Events("fixture", "", 1000)
			if err != nil {
				t.Fatal(err)
			}
			var warnings, stops int
			for _, ev := range events {
				if ev.Kind != string(domain.EventAgentStep) {
					continue
				}
				if strings.Contains(ev.Payload, progress.RetryNote) || strings.Contains(ev.Payload, progress.AlternativeNote) {
					warnings++
				}
				if strings.Contains(ev.Payload, progress.Stalled) {
					stops++
				}
			}
			if warnings < 1 || (stops == 1) != (c.stallAt > 0) || (report.Outcome == domain.Failed) != (c.stallAt > 0) {
				t.Fatalf("%v, %d warnings, %d stops", report.Outcome, warnings, stops)
			}
			for _, row := range out.Rows {
				if strings.Contains(row.Content, "progress: ") {
					t.Fatal("recovery leaked into history")
				}
			}
			if c.size > 0 && f.compactions(t, "fixture") == 0 {
				t.Fatal("missing compaction")
			}
		})
	}
}

func TestProgressChangingEvidence(t *testing.T) {
	for _, quick := range []bool{true, false} {
		t.Run(fmt.Sprint(quick), func(t *testing.T) {
			c := turnCase{chat: quick, tools: 6, size: 12000}
			f := newTurnFixture(t, c)
			f.service.SetInputBudget(func(string, string) int { return 128000 })
			f.service.SetContextPolicy(chat.ClearingPolicy(c.policy))
			f.seed(t, "fixture")
			f.validate = true
			f.checkRequest = func(msgs []providers.ChatMessage, _ int) bool {
				for _, m := range msgs {
					if strings.Contains(m.Content, "progress: ") {
						return false
					}
				}
				return true
			}
			f.check(t, "fixture", f.send(t.Context(), "fixture"))
		})
	}
}
