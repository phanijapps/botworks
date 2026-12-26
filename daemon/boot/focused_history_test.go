package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

const (
	focusQuestion      = "What is the corrected launch date for Harbor?"
	comparisonQuestion = "Compare the launch dates for Harbor and Orchard."
	focusRule          = "Always answer with the date and cite the saved report."
	focusCorrection    = "2026-05-22 correction: Harbor launches in July, not June."
	focusSource        = "Harbor report: launch in July. Source: board minutes."
	focusAnswer        = "July, according to the Harbor report and the 2026-05-22 correction."
)

type focusCase struct {
	quick, comparison, withRecall bool
}

// A question is answerable only from the original report, the dated
// correction and the reporting constraint. Every other read is a distinct
// completed exchange. The comparison also requires Orchard's evidence.
func focusedFixture(t testing.TB, ctx context.Context, scenario focusCase) releaseSend {
	t.Helper()
	c := turnCase{chat: scenario.quick}
	if scenario.withRecall && !scenario.quick {
		c.rootPrep = fixtureRecall(t)
	}
	f := newTurnFixture(t, c)
	f.service.SetInputBudget(func(string, string) int { return 128000 })
	f.service.SetContextPolicy(chat.ClearingPolicy(f.policy))
	const id = "focus"
	f.seed(t, id)
	seedFocusHistory(t, f, id)
	question := focusQuestion
	if scenario.withRecall {
		question = "What is the corrected Harbor launch date?"
		if scenario.quick {
			wireFixtureRecall(t, f)
		}
	}
	if scenario.comparison {
		question = comparisonQuestion
	}
	before, err := f.db.Replay(id, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.rounds.Add(1)
		var input struct{ Messages []providers.ChatMessage }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "fixture decode", 400)
			return
		}
		answer := focusAnswer
		if scenario.comparison {
			answer += " Orchard launches in August."
		}
		if !focusEvidence(input.Messages, question, scenario.comparison) || (scenario.withRecall && !combinedEvidence(input.Messages)) {
			http.Error(w, "missing required evidence", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`, answer)
	}))
	t.Cleanup(srv.Close)
	f.provider.BaseURL = srv.URL
	return releaseSend{
		send: func() chat.SendOutcome { return f.service.SendIn(ctx, id, question, "fixture", "model") },
		check: func(out chat.SendOutcome, report domain.TurnReport) {
			if out.Err != nil || len(out.Rows) != 2 || !strings.HasPrefix(out.Rows[1].Content, focusAnswer) || f.rounds.Load() != 1 || report.Rounds != 1 || report.Tools != 0 {
				t.Fatal("incorrect answer or work", out, report)
			}
			events, err := f.db.Events(id, "", 1000)
			if err != nil {
				t.Fatal(err)
			}
			focused := 0
			for _, event := range events {
				if event.Kind != string(domain.EventCompactionTriggered) {
					continue
				}
				if strings.Contains(event.Payload, "Harbor") || strings.Contains(event.Payload, "inventory") || strings.Contains(event.Payload, "reports/") {
					t.Fatal("private material in diagnostics")
				}
				if strings.Contains(event.Payload, "context: focused") {
					focused++
				}
			}
			if (scenario.comparison && focused != 0) || (!scenario.comparison && focused != 1) {
				t.Fatal("incorrect focused event count", focused)
			}
			after, err := f.db.Replay(id, 0, 1000)
			if err != nil || len(after) != len(before)+2 || !reflect.DeepEqual(after[:len(before)], before) {
				t.Fatal("changed stored history", err)
			}
		},
	}
}

func seedFocusHistory(t testing.TB, f *turnFixture, id string) {
	t.Helper()
	root := "exec-root-" + id
	var originals []store.Message
	appendRow := func(row store.Message) {
		row.ID = fmt.Sprintf("row-%d", len(originals))
		row.ExecutionID, row.SessionID = root, id
		if _, err := f.db.Append(row); err != nil {
			t.Fatal(err)
		}
		originals = append(originals, row)
	}
	appendRow(store.Message{Role: "user", Content: focusRule})
	appendRow(store.Message{Role: "assistant", Content: "Understood."})
	read := func(topic, body string) {
		appendRow(store.Message{Role: "user", Content: "Read the " + topic + " report."})
		call := providers.ChatToolCall{ID: "call-" + topic, Type: "function"}
		call.Function.Name = "bash"
		call.Function.Arguments = fmt.Sprintf(`{"command":"cat reports/%s.md","description":"Read the %s report"}`, strings.ToLower(topic), topic)
		calls, err := json.Marshal([]providers.ChatToolCall{call})
		if err != nil {
			t.Fatal(err)
		}
		appendRow(store.Message{Role: "assistant", ToolCalls: string(calls)})
		appendRow(store.Message{Role: "tool", ToolName: "shell", ToolCallID: call.ID, Content: body})
		appendRow(store.Message{Role: "assistant", Content: "Read the " + topic + " report."})
	}
	read("Harbor", focusSource)
	read("Orchard", "Orchard launch in August. "+strings.Repeat("inventory ", 1200))
	for i := range 24 {
		topic := fmt.Sprintf("District%d", i)
		read(topic, topic+" report: "+strings.Repeat("inventory ", 1200))
	}
	appendRow(store.Message{Role: "user", Content: focusCorrection})
	appendRow(store.Message{Role: "assistant", Content: "The recorded launch date is July."})
	child, err := f.db.CreateChildExecution(id, root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Append(store.Message{ID: "child", SessionID: id, ExecutionID: child, Role: "user", Content: "private child evidence"}); err != nil {
		t.Fatal(err)
	}
}

func TestFocusedProtectedTurns(t *testing.T) {
	for _, mode := range []string{"attachment", "picked"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			f := newTurnFixture(t, turnCase{chat: true, tools: 2})
			f.service.SetExtraTools(func() []domain.Tool { return []domain.Tool{f} })
			const id = "focus"
			f.seed(t, id)
			seedFocusHistory(t, f, id)
			f.service.SetInputBudget(func(string, string) int { return 128000 })
			f.service.SetContextPolicy(chat.ClearingPolicy(f.policy))
			var opts []chat.SendOption
			if mode == "attachment" {
				file, err := f.db.StageAttachment(ctx, id, 0, "notes.txt", 4, 8, strings.NewReader("blue"))
				if err != nil {
					t.Fatal(err)
				}
				ctx = store.WithAttachmentSend(ctx, store.AttachmentSend{ID: "submission", Text: focusQuestion, Files: []string{file.ID}, MaxFile: 4, MaxMessage: 8})
			} else {
				_, _, pick := setupHarbor(t, "picked")
				opts = append(opts, chat.WithPreparedPick(pick))
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input struct{ Messages []providers.ChatMessage }
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					http.Error(w, "bad request", 400)
					return
				}
				for _, msg := range input.Messages {
					if strings.Contains(msg.Content, "optional report omitted") {
						t.Error("protected turn used focused reads")
					}
				}
				f.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			f.provider.BaseURL = srv.URL
			out := f.service.SendIn(ctx, id, focusQuestion, "fixture", "model", opts...)
			f.check(t, id, out)
		})
	}
}

func focusEvidence(msgs []providers.ChatMessage, question string, comparison bool) bool {
	var rule, source, correction, orchard bool
	var pending string
	var reads, omitted int
	for _, m := range msgs {
		if strings.Contains(m.Content, "private child") {
			return false
		}
		if pending != "" && (m.Role != "tool" || m.ToolCallID != pending) {
			return false
		}
		if len(m.ToolCalls) > 0 {
			if len(m.ToolCalls) != 1 || m.Role != "assistant" {
				return false
			}
			pending = m.ToolCalls[0].ID
		}
		if m.Role == "tool" {
			if pending == "" {
				return false
			}
			reads++
			if strings.Contains(m.Content, "optional report omitted") {
				omitted++
			}
			pending = ""
		}
		switch {
		case m.Content == focusRule:
			rule = true
		case strings.Contains(m.Content, focusSource):
			source = rule && m.ToolCallID == "call-Harbor"
		case m.Content == focusCorrection:
			correction = source
		case strings.Contains(m.Content, "Orchard launch in August"):
			orchard = true
		}
	}
	return reads == 26 && pending == "" && correction && (comparison && orchard && omitted == 0 || !comparison && omitted == 21) && strings.HasSuffix(msgs[len(msgs)-1].Content, question)
}

func TestFocusedHistory(t *testing.T) {
	for _, quick := range []bool{true, false} {
		for _, comparison := range []bool{false, true} {
			var report domain.TurnReport
			ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
			turn := focusedFixture(t, ctx, focusCase{quick: quick, comparison: comparison})
			out := turn.send()
			turn.check(out, report)
		}
	}
}

func BenchmarkFocusedHistory(b *testing.B) {
	for _, quick := range []bool{true, false} {
		for _, comparison := range []bool{false, true} {
			name := fmt.Sprintf("chat-%t/comparison-%t", quick, comparison)
			b.Run(name, func(b *testing.B) {
				benchmarkFocus(b, focusCase{quick: quick, comparison: comparison})
			})
		}
	}
}

func benchmarkFocus(b *testing.B, scenario focusCase) {
	b.Helper()
	var elapsed []int64
	var reports []domain.TurnReport
	for i := -1; i < b.N; i++ {
		b.StopTimer()
		var report domain.TurnReport
		ctx := domain.WithTurnObserver(b.Context(), func(r domain.TurnReport) { report = r })
		turn := focusedFixture(b, ctx, scenario)
		if i >= 0 {
			b.StartTimer()
		}
		start := time.Now()
		out := turn.send()
		wall := time.Since(start)
		b.StopTimer()
		turn.check(out, report)
		if i >= 0 {
			elapsed = append(elapsed, wall.Microseconds())
			reports = append(reports, report)
		}
	}
	reportPercentiles(b, "", elapsed)
	reportWork(b, reports)
}
