package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

const (
	recallWard      = "observatory"
	recallCurrent   = "Harbor launches in July."
	recallConflict  = "Harbor launch might slip to August."
	recallPrivate   = "Harbor private schedule."
	recallOversized = "Harbor oversized appendix"
)

// Use the real fused lookup, including graph hits, and a revision that
// inherits the entity. Two realms independently recorded the same finding.
func sharedRecallFixture(t testing.TB) *alaya.System {
	t.Helper()
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	sys, err := alaya.OpenInMemory(bus)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sys.Close() })
	if _, err := sys.UpsertEntity(t.Context(), domain.EntityUpsert{Name: "Harbor", Type: "other"}); err != nil {
		t.Fatal(err)
	}
	save := func(realm domain.MemoryRealm, content, date string) string {
		t.Helper()
		results, err := sys.Remember(t.Context(), []domain.Observation{{
			Kind: domain.MemoryKindFact, Content: content, ValidFrom: date, Entities: []string{"Harbor"},
		}}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "fixture", Realm: realm})
		if err != nil {
			t.Fatal(err)
		}
		return results[0].Record.ID
	}
	old := save(domain.RealmUser, "Harbor launches in June.", "2025-05-20")
	_, err = sys.Revise(t.Context(), domain.ReviseRequest{Supersedes: old, Content: recallCurrent}, domain.AlayaHostContext{Source: domain.SourceUser, Realm: domain.RealmUser})
	if err != nil {
		t.Fatal(err)
	}
	save(domain.RealmShared, recallCurrent, "2025-05-22")
	save(domain.RealmShared, recallConflict, "2025-05-23")
	save(domain.RealmForWard(recallWard), recallPrivate, "")
	save(domain.RealmForWard("another"), "Harbor secret.", "")
	save(domain.RealmUser, recallOversized+strings.Repeat(" detail", 1200), "")
	return sys
}

func TestSharedRecall(t *testing.T) {
	sys := sharedRecallFixture(t)
	page, err := sys.Recall(t.Context(), domain.RecallRequest{Query: "Harbor", Limit: 6}, domain.AlayaHostContext{})
	if err != nil {
		t.Fatal(err)
	}
	lines, facts := chat.CompactRecall(page.Items)
	quick := sysprompt.RecallBody(lines)
	limited, err := alayaRecallFn(sys)(t.Context(), recallWard, "Harbor", 1)
	if err != nil || len(limited.Facts) > 1 {
		t.Fatal("agent exceeded explicit recall limit", err)
	}
	for _, ward := range []string{"", recallWard} {
		excerpt, err := alayaRecallFn(sys)(t.Context(), ward, "Harbor", 8)
		if err != nil {
			t.Fatal(err)
		}
		agent, memory, knowledge := excerpt.AgentContext()
		t.Logf("ward %q: %d bytes, %d memory, %d graph, current copies=%d, dated=%t, oversized=%t", ward, len(agent), memory, knowledge, strings.Count(agent, recallCurrent), strings.Contains(agent, "2025-05-23"), strings.Contains(agent, recallOversized))
		expected := 2
		if ward != "" {
			expected++
		}
		if memory != 0 || knowledge != expected || !sharedEvidence(agent) || strings.Contains(agent, recallPrivate) != (ward != "") {
			t.Fatal("incorrect agent scope or findings")
		}
	}
	t.Logf("quick: %d bytes, %d facts for allowance, current copies=%d, dated=%t, oversized=%t", len(quick), len(facts), strings.Count(quick, recallCurrent), strings.Contains(quick, "2025-05-23"), strings.Contains(quick, recallOversized))
	if len(facts) != 0 || !sharedEvidence(quick) || strings.Contains(quick, recallPrivate) {
		t.Fatal("incorrect Quick Chat scope or findings")
	}
}

func sharedEvidence(body string) bool {
	for _, want := range []string{"user correction, saved ", "agent, valid from 2025-05-22", "agent, valid from 2025-05-23", recallCurrent, recallConflict, sysprompt.RecallOmission} {
		if strings.Count(body, want) != 1 {
			return false
		}
	}
	return !strings.Contains(body, "Harbor secret") && !strings.Contains(body, "June") && !strings.Contains(body, recallOversized)
}

func fixtureRecall(t testing.TB) *einohand.RootPrep {
	return &einohand.RootPrep{
		Recall: alayaRecallFn(sharedRecallFixture(t)),
		RenderKind: func(_ string, inputs sysprompt.Inputs, _ bool) (string, error) {
			return inputs["recall"]()
		},
	}
}

func wireFixtureRecall(t testing.TB, f *turnFixture) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "quick_chat.yaml"), []byte("- role!: role\n- context: $recall\n"), 0600); err != nil {
		t.Fatal(err)
	}
	renderer := sysprompt.NewRenderer(home, func() registry.Snapshot {
		return registry.Snapshot{Prompts: map[string]registry.Prompt{"role": {Name: "role", Raw: "Answer clearly."}}}
	}, nil)
	wireLeanChat(f.service, sharedRecallFixture(t), renderer, func(string) []registry.SkillEntry { return nil }, chat.NewSkillSuggester(home, nil))
}

func combinedEvidence(messages []providers.ChatMessage) bool {
	for _, msg := range messages {
		if sharedEvidence(msg.Content) && !strings.Contains(msg.Content, recallPrivate) {
			return true
		}
	}
	return false
}

func TestSharedRecallFollowUp(t *testing.T) {
	for _, quick := range []bool{true, false} {
		var report domain.TurnReport
		ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
		turn := focusedFixture(t, ctx, focusCase{quick: quick, withRecall: true})
		out := turn.send()
		turn.check(out, report)
		if strings.Contains(out.Rows[0].Content, recallConflict) {
			t.Fatal("recalled material persisted in the user message")
		}
	}
}

func BenchmarkSharedRecall(b *testing.B) {
	for _, quick := range []bool{true, false} {
		name := "agent"
		if quick {
			name = "chat"
		}
		b.Run(name, func(b *testing.B) {
			benchmarkFocus(b, focusCase{quick: quick, withRecall: true})
		})
	}
}
