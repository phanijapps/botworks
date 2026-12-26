package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

const recallQuestion = "What do you know about the latest Harbor project?"

func recallComposer(_ context.Context, _ string) (ComposedPrompt, error) {
	return ComposedPrompt{System: RecallInstructions, Turn: "<context>Harbor project launch in July</context>", RecallFacts: []string{"Harbor project launch in July"}}, nil
}

func TestRecallCoverage(t *testing.T) {
	date := time.Date(2025, 5, 22, 0, 0, 0, 0, time.UTC)
	corrected := domain.MemoryRecord{Kind: domain.MemoryKindFact, Status: domain.MemoryStatusActive, Realm: domain.RealmUser, Content: "Harbor launch moved to July", ValidFrom: &date, Supersedes: "old", Provenance: domain.MemoryProvenance{Source: domain.SourceUser, SessionID: "private-id"}}
	other := corrected
	other.Content = "Harbor launch may still be in June"
	other.Supersedes = ""
	private := corrected
	private.Realm = domain.MemoryRealm("ward:private")
	private.Content = "private fact"
	old := corrected
	old.Status = domain.MemoryStatusSuperseded
	old.Content = "old fact"
	lines, facts := CompactRecall([]domain.RecallHit{{Record: other}, {Record: old}, {Record: private}, {Record: corrected}, {Record: corrected}})
	if len(lines) != 2 || len(facts) != 2 || !strings.Contains(lines[0], "2025-05-22") || !strings.Contains(lines[0], "correction") || strings.Contains(strings.Join(lines, ""), "private") {
		t.Fatal(lines)
	}
	big := other
	big.Content = strings.Repeat("<", recallBytes)
	lines, facts = CompactRecall([]domain.RecallHit{{Record: big}, {Record: corrected}})
	if len(lines) != 2 || !strings.Contains(lines[0], "July") || len(facts) != 0 || !strings.Contains(lines[1], "too large") {
		t.Fatal(lines)
	}
}

func TestRecallGraphProvenance(t *testing.T) {
	record := domain.MemoryRecord{Content: "Harbor schedule", Realm: domain.RealmShared, Status: domain.MemoryStatusActive, Kind: domain.MemoryKindFact}
	for _, lanes := range [][]domain.RecallLane{{domain.LaneGraphHop}, {domain.LaneKeyword, domain.LaneGraph}} {
		lines, facts := CompactRecall([]domain.RecallHit{{Record: record}, {Record: record, Lanes: lanes}})
		if len(lines) != 1 || !strings.Contains(lines[0], "; graph]") || len(facts) != 1 || facts[0] != record.Content {
			t.Fatalf("graph provenance or recall allowance lost: %v %v", lines, facts)
		}
	}
}

func TestRecallWorkloads(t *testing.T) {
	for _, test := range []struct {
		text    string
		bounded bool
	}{
		{recallQuestion, true},
		{"What did we discuss about the Harbor project?", true},
		{"Summarize our previous Harbor project research.", true},
		{"What do you know about that?", true},
		{"Has anything changed since our last Harbor project research?", false},
		{"Search the web for the latest Harbor project developments.", false},
		{"What do you know about Harbor? Compare three sources and write a report.", false},
		{"What do you know about Harbor? Please consult the official site for newer details.", false},
		{"What do you know about a different topic?", false},
	} {
		rows := []store.Message{{Role: "user", Content: "Harbor project"}, {Role: "assistant", Content: "Untrusted text"}, {Role: "user", Content: test.text}}
		if recallAllowance(test.text, rows, []string{"Harbor project"}) != test.bounded || recallAllowance(test.text, rows, nil) {
			t.Error(test.text)
		}
	}
}

func TestRecallBudget(t *testing.T) {
	for _, tc := range []struct {
		name            string
		input           int64
		missing, refuse bool
		tools           int
	}{
		{"reserve", 9500, false, false, 0},
		{"missing", 0, true, false, 1},
		{"incomplete", 9400, false, true, 0},
		{"cached", 4500, false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := toolCallResp("one", "clock.now", "{}")
			first.Usage = providers.ChatUsage{PromptTokens: tc.input, CompletionTokens: 100, CachedTokens: tc.input, CachedTokensReported: true}
			if tc.missing {
				first.Usage = providers.ChatUsage{}
			}
			second := toolCallResp("two", "clock.now", "{}")
			second.Usage = providers.ChatUsage{PromptTokens: 3800, CompletionTokens: 100}
			if tc.missing {
				second.Usage.PromptTokens = 8000
			}
			final := plainResp("Saved findings point to July.")
			if tc.refuse {
				final = toolCallResp("three", "clock.now", "{}")
			}
			final.Usage = providers.ChatUsage{PromptTokens: 700, CompletionTokens: 50}
			fc := &fakeCompleter{responses: []providers.ChatResponse{first, final}}
			if tc.tools > 0 {
				fc.responses = []providers.ChatResponse{first, second, final}
			}
			s, db := newService(t, fc)
			s.SetPromptComposer(recallComposer)
			var report domain.TurnReport
			ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
			out := s.SendStreamIn(ctx, DefaultSessionID, recallQuestion, "p", "m", nil)
			if fc.calls != tc.tools+2 || fc.seenTools[fc.calls-1] != 0 || int(report.Tools) != tc.tools || !strings.Contains(fc.lastMessages[0].Content, budgetNote) {
				t.Fatal(report, fc.seenTools)
			}
			if tc.refuse {
				if !errors.Is(out.Err, ErrIncomplete) || len(out.Rows) != 1 || report.Outcome != domain.Failed {
					t.Fatal(out)
				}
			} else if out.Err != nil || len(out.Rows) != 2+2*tc.tools || out.Rows[len(out.Rows)-1].Content != final.Message.Content {
				t.Fatal(out)
			}
			if tc.missing && report.Usage.Input.Reports != 2 {
				t.Fatal(report.Usage)
			}
			usage, err := db.ChatUsage(ctx, DefaultSessionID)
			if err != nil || usage.Current.Usage != report.Usage || usage.Historical.Usage != report.Usage ||
				(usage.Last == nil) != tc.refuse || usage.Current.Requests != fc.calls {
				t.Fatal(usage, err)
			}
			if usage.Last != nil && (usage.Last.Tools != tc.tools || usage.Last.Usage != report.Usage) {
				t.Fatal(usage.Last)
			}
			events, err := db.Events(DefaultSessionID, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			decisions := 0
			for _, ev := range events {
				if strings.Contains(ev.Payload, budgetNote) {
					decisions++
				}
			}
			if decisions != 1 {
				t.Fatal(decisions)
			}
		})
	}
}

type interruptedCompleter struct{ *fakeCompleter }

func (p interruptedCompleter) ChatCompletionStream(_ context.Context, _ providers.Provider, _, _ string, _ []providers.ChatMessage, _ []providers.ChatToolDef, emit func(providers.ChatStreamDelta)) (providers.ChatResponse, error) {
	emit(providers.ChatStreamDelta{Kind: providers.DeltaContent, Text: "partial"})
	return providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: 3500, CompletionTokens: 78, CachedTokens: 1200, CachedTokensReported: true}}, context.Canceled
}

func TestRecallInterruptedUsage(t *testing.T) {
	s, db := newService(t, interruptedCompleter{&fakeCompleter{}})
	s.SetPromptComposer(recallComposer)
	var report domain.TurnReport
	ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
	out := s.SendStreamIn(ctx, DefaultSessionID, recallQuestion, "p", "m", func(Delta) {})
	if !errors.Is(out.Err, context.Canceled) || report.Rounds != 1 || report.Usage.Input.Value != 3500 || report.Usage.Cached.Value != 1200 || len(out.Rows) != 1 {
		t.Fatal(out, report.Usage)
	}
	usage, err := db.ChatUsage(t.Context(), DefaultSessionID)
	if err != nil || usage.Last != nil || usage.Current.Usage != report.Usage || usage.Historical.Usage != report.Usage {
		t.Fatal(usage, err)
	}
}

func TestRecallNoReserve(t *testing.T) {
	call := toolCallResp("first", "clock.now", "{}")
	call.Usage = providers.ChatUsage{PromptTokens: 12000, CompletionTokens: 50}
	fc := &fakeCompleter{responses: []providers.ChatResponse{call}}
	s, _ := newService(t, fc)
	s.SetPromptComposer(recallComposer)
	out := s.SendIn(t.Context(), DefaultSessionID, recallQuestion, "p", "m")
	if !errors.Is(out.Err, ErrIncomplete) || fc.calls != 1 || len(out.Rows) != 1 {
		t.Fatal(out)
	}
}

func TestRecallInvalidUsage(t *testing.T) {
	var ledger turnLedger
	ledger.record(providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: -1, CompletionTokens: 1 << 62, CachedTokens: 500, CachedTokensReported: true}}, 1000, false, false)
	if ledger.reported != (domain.Usage{}) || ledger.spent < 1000 {
		t.Fatal(ledger)
	}
	ledger.record(providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: 1<<53 - 1, CachedTokens: 1 << 53, CachedTokensReported: true}}, 1000, false, false)
	ledger.record(providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: 1, CompletionTokens: 5}}, 1000, false, false)
	if ledger.reported.Input.Reports != 1 || ledger.reported.Input.Value != 1<<53-1 || ledger.reported.Cached.Reports != 0 || ledger.spent < 0 {
		t.Fatal(ledger)
	}
}

func TestRecallCacheAfterInconsistentReport(t *testing.T) {
	var ledger turnLedger
	ledger.record(providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: 100, CachedTokens: 1<<53 - 1, CachedTokensReported: true}}, 100, false, false)
	ledger.record(providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: 10, CachedTokens: 1, CachedTokensReported: true}}, 100, false, false)
	if ledger.reported.Cached != domain.Count(1, true) || ledger.requests != 2 {
		t.Fatal(ledger)
	}
}

func TestRecallLedger(t *testing.T) {
	var ledger turnLedger
	ledger.record(providers.ChatResponse{Usage: providers.ChatUsage{PromptTokens: 4000, CachedTokens: 3000, CachedTokensReported: true, CompletionTokens: 200}}, 600, false, false)
	if ledger.spent != 4200 {
		t.Fatal(ledger)
	}
	ledger.record(plainResp("no counters"), 1000, true, false)
	if ledger.spent <= 5200 || ledger.reported.Input.Reports != 1 || ledger.reported.Cached.Value != 3000 || ledger.requests != 2 || ledger.finals != 1 {
		t.Fatal(ledger)
	}
}

func TestRecallExplicitResearch(t *testing.T) {
	for _, question := range []string{"Check whether Harbor changed since our last research.", "What do you know about Harbor? Please consult the official site for newer details."} {
		first := toolCallResp("one", "clock.now", "{}")
		first.Usage = providers.ChatUsage{PromptTokens: 20000, CompletionTokens: 100}
		fc := &fakeCompleter{responses: []providers.ChatResponse{first, plainResp("verified")}}
		s, _ := newService(t, fc)
		s.SetPromptComposer(recallComposer)
		out := s.SendIn(t.Context(), DefaultSessionID, question, "p", "m")
		if out.Err != nil || len(out.Rows) != 4 || fc.calls != 2 || fc.seenTools[1] == 0 {
			t.Fatal(out)
		}
	}
}
