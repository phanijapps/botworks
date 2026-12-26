package boot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/engine/einohand/skills"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

const harborQuestion = "What do you know about the latest Harbor project?"
const harborFact = "Harbor project research on 2025-05-20 found the launch in June."
const harborCorrection = "Correction on 2025-05-22: Harbor project launch is July, not June."
const harborAnswer = "The saved findings from 2025-05-20, corrected on 2025-05-22, put launch in July."

// Scripted costs describe the motivating workload. The harness separately
// measures actual request bytes, local wall time and tool executions.
type harborProvider struct {
	store                         *store.Store
	calls, tools, loads, evidence int
	verified                      bool
	budgetMode                    string
}

func (p *harborProvider) Def() domain.Def {
	return domain.Def{Name: "research", Description: "Local fixture for research operations"}
}

func (p *harborProvider) Exec(_ context.Context, args string) domain.Result {
	p.tools++
	switch args {
	case `{"action":"load"}`:
		p.loads++
		return domain.Result{Output: strings.Repeat("Search procedure. ", 1300)}
	case `{"action":"web"}`:
		p.verified = true
		return domain.Result{Output: "Fixture verification: no changes."}
	default:
		return domain.Result{Output: "Fixture evidence " + args + " " + strings.Repeat("details ", 180)}
	}
}

func (p *harborProvider) ChatCompletion(_ context.Context, _ providers.Provider, _, _ string, messages []providers.ChatMessage, defs []providers.ChatToolDef) (providers.ChatResponse, error) {
	p.calls++
	var system, turn string
	for _, m := range messages {
		if m.Role == "system" {
			system = m.Content
		}
		if m.Role == "user" {
			turn = m.Content
		}
	}
	if p.calls == 1 {
		if start, end := strings.Index(turn, "<context>"), strings.Index(turn, "</context>"); start >= 0 && end > start {
			p.evidence = end - start
		}
	}
	known := strings.Contains(turn, harborFact) && strings.Contains(turn, harborCorrection)
	fresh := strings.Contains(turn, "Search the web") || strings.Contains(turn, "Has anything changed")
	answer := harborAnswer
	if fresh {
		answer = "Fixture verification: no changes."
	}
	if !known && !fresh {
		answer = "The saved evidence is insufficient. Would you like a check?"
	}
	response := providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: answer}, FinishReason: "stop"}
	input := []int64{5000, 11000, 11000, 11000, 11000, 11000, 11500, 12355}
	cached := []int64{0, 7000, 7000, 7000, 7000, 7000, 8000, 8712}
	output := []int64{500, 600, 600, 600, 600, 600, 600, 1118}
	i := min(p.calls-1, 7)
	response.Usage = providers.ChatUsage{PromptTokens: input[i], CachedTokens: cached[i], CachedTokensReported: true, CompletionTokens: output[i]}
	if strings.Contains(turn, "Harbor launch moved to August") && !strings.Contains(turn, harborFact) {
		response.Message.Content = "The saved correction puts Harbor launch in August."
		return response, nil
	}
	if strings.Contains(turn, "Check unavailable sources") {
		response.Message.Content = "The source is unavailable. I cannot verify changes."
		return response, nil
	}
	if strings.Contains(turn, "Harbor project launch is September") {
		response.Message.Content = "The findings conflict. Please confirm the launch date."
		return response, nil
	}
	if strings.Contains(turn, "Harbor project correction") {
		response.Message.Content = "Your correction supersedes the earlier finding. Launch is October."
		return response, nil
	}
	if p.budgetMode != "" {
		if p.calls == 1 {
			response.Usage.PromptTokens = 9500
			response.Usage.CachedTokens = 6000
			return harborCalls(response, p.calls, "web"), nil
		}
		if len(defs) != 0 {
			return providers.ChatResponse{}, errors.New("synthesis offered tools")
		}
		response.Usage = providers.ChatUsage{PromptTokens: 700, CompletionTokens: 50, CachedTokensReported: true}
		if p.budgetMode == "incomplete" {
			return harborCalls(response, p.calls, "web"), nil
		}
	}
	if fresh && !p.verified {
		return harborCalls(response, p.calls, "web"), nil
	}
	if !known || fresh || strings.Contains(turn, "Use the search skill") || strings.Contains(system, "Answer from sufficient saved evidence") || p.calls == 8 {
		return response, nil
	}
	// The legacy script pursues redundant evidence until the hard final
	// round, asks once more, then responds to the refusal.
	steps := [][]string{{"load", "memory", "directory", "report"}, {"web"}, {"report-2"}, {"memory-2"}, {"directory-2"}, {"web-2"}, {"web-3"}}
	if len(defs) == 0 && p.calls < 7 {
		return response, nil
	}
	return harborCalls(response, p.calls, steps[p.calls-1]...), nil
}

func harborCalls(res providers.ChatResponse, round int, names ...string) providers.ChatResponse {
	res.FinishReason = "tool_calls"
	res.Message.Content = ""
	for i, name := range names {
		call := providers.ChatToolCall{ID: fmt.Sprintf("c%d-%d", round, i), Type: "function"}
		call.Function.Name = "research"
		call.Function.Arguments = fmt.Sprintf(`{"action":%q}`, name)
		res.Message.ToolCalls = append(res.Message.ToolCalls, call)
	}
	return res
}

type harborEmbedder struct{}

func (harborEmbedder) EmbedQuery(context.Context, string) ([]float64, error) {
	return []float64{1, 0}, nil
}
func (harborEmbedder) EmbedPassages(_ context.Context, texts []string) ([][]float64, error) {
	vectors := make([][]float64, len(texts))
	for i := range texts {
		vectors[i] = []float64{1, 0}
	}
	return vectors, nil
}
func (harborEmbedder) Close() error { return nil }

func setupHarbor(t testing.TB, name string) (*chat.Service, *harborProvider, *skills.PreparedPick) {
	t.Helper()
	home := t.TempDir()
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	memory, err := alaya.OpenInMemory(bus)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = memory.Close() })
	memory.SetEmbedder(harborEmbedder{})
	var records []domain.Observation
	if name != "missing" {
		records = append(records, domain.Observation{Kind: domain.MemoryKindFact, Content: harborFact, ValidFrom: "2025-05-20"})
		if name == "conflict" {
			records = append(records, domain.Observation{Kind: domain.MemoryKindFact, Content: "Harbor project launch is September", ValidFrom: "2025-05-22"})
		}
		if name != "stale" && name != "superseded" {
			records = append(records, domain.Observation{Kind: domain.MemoryKindFact, Content: harborCorrection, ValidFrom: "2025-05-22"})
		}
		saved, err := memory.Remember(t.Context(), records, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root", Realm: domain.RealmUser})
		if err != nil {
			t.Fatal(err)
		}
		if name == "superseded" {
			correction, err := memory.Revise(t.Context(), domain.ReviseRequest{Supersedes: saved[0].Record.ID, Content: "Harbor launch moved to August"}, domain.AlayaHostContext{Source: domain.SourceUser, SessionID: "prior", Realm: domain.RealmUser})
			if err != nil {
				t.Fatal(err)
			}
			saved = append(saved, domain.RememberResult{Record: &correction})
		}
		for _, result := range saved {
			if err := memory.SetRecordEmbeddings(t.Context(), []domain.RecordEmbedding{{RecordID: result.Record.ID, Embedding: []float64{1, 0}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	kind := "- role!: role\n- context: $recall\n"
	if name == "disabled" {
		kind = "- role!: role\n"
	}
	if err = os.WriteFile(filepath.Join(home, "quick_chat.yaml"), []byte(kind), 0600); err != nil {
		t.Fatal(err)
	}
	renderer := sysprompt.NewRenderer(home, func() registry.Snapshot {
		return registry.Snapshot{Prompts: map[string]registry.Prompt{"role": {Name: "role", Raw: "Answer clearly."}}}
	}, nil)
	root := filepath.Join(home, "skills")
	skillFile(t, filepath.Join(root, "search", "SKILL.md"), "search", strings.Repeat("Search procedure. ", 1300), false)
	rows, errs := registry.ScanSkillDir(root, "user")
	if len(errs) != 0 || len(rows) != 1 {
		t.Fatal(errs)
	}
	rows[0].Description = "Harbor project latest research search"
	db, err := store.Open(filepath.Join(home, "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p := &harborProvider{store: db}
	svc := chat.New(db, func(string) (providers.Provider, error) { return providers.Provider{Name: "local"}, nil }, func(context.Context, providers.Provider) (string, error) { return "fixture", nil }, p, staticProvider{[]domain.Tool{p}}, bus, nil)
	wireLeanChat(svc, memory, renderer, func(string) []registry.SkillEntry { return rows }, chat.NewSkillSuggester(home, nil))
	svc.SetInputBudget(func(string, string) int { return 128000 })
	svc.SetContextPolicy(chat.ClearingPolicy(turnCase{}.policy))
	var pick *skills.PreparedPick
	if name == "picked" {
		pick, err = skills.PreparePick(rows, func(registry.SkillEntry) (string, bool) { return root, true }, "search", "")
		if err != nil {
			t.Fatal(err)
		}
	}
	return svc, p, pick
}

func TestQuickChatUsageAfterClear(t *testing.T) {
	svc, p := prepareClearedHarbor(t)
	out := svc.SendStreamIn(t.Context(), "default", harborQuestion, "local", "model", nil)
	checkClearedHarbor(t, p, out)
}

func prepareClearedHarbor(t testing.TB) (*chat.Service, *harborProvider) {
	t.Helper()
	svc, p, _ := setupHarbor(t, "recall")
	ctx := t.Context()
	prev := svc.SendIn(ctx, "default", "Search the web for Harbor updates.", "local", "model")
	if prev.Err != nil {
		t.Fatal(prev.Err)
	}
	earlier, err := p.store.ChatUsage(ctx, "default")
	if err != nil || earlier.Last == nil || earlier.Historical.Usage.Input.Value != 16000 {
		t.Fatal(earlier, err)
	}
	if err := p.store.ClearSession("default"); err != nil {
		t.Fatal(err)
	}
	*p = harborProvider{store: p.store}
	return svc, p
}

func checkClearedHarbor(t testing.TB, p *harborProvider, out chat.SendOutcome) {
	t.Helper()
	ctx := t.Context()
	dbPath := p.store.Path()
	if out.Err != nil || p.calls != 1 || p.tools != 0 || out.Rows[1].Content != harborAnswer {
		t.Fatal(out)
	}
	reopened, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	usage, err := reopened.ChatUsage(ctx, "default")
	if err != nil || usage.Last == nil || usage.Last.Requests != 1 || usage.Last.Usage.Input.Value != 5000 || usage.Current.Usage.Input.Value != 5000 || usage.Historical.Usage.Input.Value != 21000 || usage.Historical.Usage.Output.Value != 1600 {
		t.Fatal(usage, err)
	}
}

func TestQuickChatHarbor(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		verify     bool
	}{
		{"recall", harborQuestion, false},
		{"history", "What did we discuss about the Harbor project?", false},
		{"summary", "Summarize our previous Harbor project research.", false},
		{"missing", harborQuestion, false},
		{"disabled", harborQuestion, false},
		{"stale", harborQuestion, false},
		{"superseded", harborQuestion, false},
		{"unavailable", "Check unavailable sources for the Harbor project.", false},
		{"conflict", harborQuestion, false},
		{"correction", "Harbor project correction: launch is October.", false},
		{"fresh", "Search the web for the latest Harbor project developments.", true},
		{"verify", "Has anything changed since our last Harbor project research?", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, p, _ := setupHarbor(t, tc.name)
			out := svc.SendStreamIn(t.Context(), "default", tc.text, "local", "model", nil)
			if out.Err != nil || p.calls > 2 || p.loads != 0 || p.verified != tc.verify || out.Rows[0].Content != tc.text {
				t.Fatal(out, p)
			}
			answer := out.Rows[len(out.Rows)-1].Content
			switch tc.name {
			case "missing", "disabled", "stale":
				if !strings.Contains(answer, "insufficient") || p.tools != 0 {
					t.Fatal(out)
				}
				if tc.name == "disabled" && p.evidence != 0 {
					t.Fatal("disabled recall leaked")
				}
			case "superseded", "unavailable":
				if p.tools != 0 || !strings.Contains(answer, map[string]string{"superseded": "August", "unavailable": "unavailable"}[tc.name]) {
					t.Fatal(out)
				}
			case "conflict", "correction":
				if p.tools != 0 || !strings.Contains(answer, map[string]string{"conflict": "conflict", "correction": "October"}[tc.name]) {
					t.Fatal(out)
				}
			case "fresh", "verify":
				if p.tools != 1 || !strings.Contains(answer, "verification") {
					t.Fatal(out)
				}
			default:
				if answer != harborAnswer || p.tools != 0 || p.evidence == 0 {
					t.Fatal(out)
				}
			}
		})
	}
}

func BenchmarkHarborRecall(b *testing.B) {
	for _, name := range []string{"recall", "stale", "missing", "fresh", "verify", "picked", "post-clear", "budget", "incomplete"} {
		b.Run(name, func(b *testing.B) {
			var elapsed []int64
			var reports []domain.TurnReport
			var report domain.TurnReport
			var p *harborProvider
			for i := -1; i < b.N; i++ {
				b.StopTimer()
				var svc *chat.Service
				var pick *skills.PreparedPick
				if name == "post-clear" {
					svc, p = prepareClearedHarbor(b)
				} else {
					svc, p, pick = setupHarbor(b, name)
				}
				if name == "budget" || name == "incomplete" {
					p.budgetMode = name
				}
				question := harborQuestion
				switch name {
				case "fresh":
					question = "Search the web for the latest Harbor project developments."
				case "verify":
					question = "Has anything changed since our last Harbor project research?"
				case "picked":
					question = "Use the search skill for the Harbor project."
				}
				ctx := domain.WithTurnObserver(b.Context(), func(r domain.TurnReport) { report = r })
				if i >= 0 {
					b.StartTimer()
				}
				start := time.Now()
				out := svc.SendIn(ctx, "default", question, "local", "model", chat.WithPreparedPick(pick))
				duration := time.Since(start)
				b.StopTimer()
				if i >= 0 {
					elapsed = append(elapsed, duration.Microseconds())
					reports = append(reports, report)
				}
				if name == "incomplete" {
					if !errors.Is(out.Err, chat.ErrIncomplete) || len(out.Rows) != 1 || report.Outcome != domain.Failed || p.calls != 2 || p.tools != 0 {
						b.Fatal(out, report)
					}
					continue
				}
				if name == "post-clear" {
					checkClearedHarbor(b, p, out)
				}
				if name == "budget" && (p.calls != 2 || p.tools != 0 || report.Usage.Input.Value != 10200 || report.Usage.Cached.Value != 6000) {
					b.Fatal(report)
				}
				if out.Err != nil || len(out.Rows) < 2 || int(report.Rounds) != p.calls || int(report.Tools) != p.tools {
					b.Fatal(out.Err, report)
				}
				if (name == "recall" || name == "budget") && (out.Rows[len(out.Rows)-1].Content != harborAnswer || !strings.Contains(out.Rows[0].Skills, "search")) {
					b.Fatal("missing answer or offer", out.Rows[0].Skills)
				}
				if (name == "fresh" || name == "verify") && !p.verified {
					b.Fatal("missing check")
				}
			}
			reportPercentiles(b, "", elapsed)
			reportWork(b, reports)
			for k, v := range map[string]int64{"rounds": int64(p.calls), "tools": int64(p.tools), "loads": int64(p.loads), "evidence_B": int64(p.evidence), "estimated_input": report.Estimate, "input": report.Usage.Input.Value, "cached": report.Usage.Cached.Value, "output": report.Usage.Output.Value, "total": report.Usage.Input.Value + report.Usage.Output.Value} {
				b.ReportMetric(float64(v), k)
			}
		})
	}
}
