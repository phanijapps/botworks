package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// Negative control for the release decision. Smaller final requests must
// never hide extra work or a missing required fact.
func TestReleaseRegression(t *testing.T) {
	run := func(tools int, repeat bool) domain.TurnReport {
		f := newTurnFixture(t, turnCase{size: 12000, repeat: repeat, tools: tools})
		f.validate = true
		f.seed(t, "control")
		var r domain.TurnReport
		ctx := domain.WithTurnObserver(t.Context(), func(report domain.TurnReport) { r = report })
		f.check(t, "control", f.send(ctx, "control"))
		return r
	}
	base, repeated := run(4, false), run(8, true)
	// Hold the final request shorter in the negative control by making
	// its earlier evidence eligible for exact folding.
	final := func(r domain.TurnReport) int {
		var n int
		for _, span := range r.Spans {
			if span.Phase == domain.ProviderCall {
				n = span.Estimate
			}
		}
		return n
	}
	t.Logf("final %d → %d, cumulative %d → %d, tools %d → %d", final(base), final(repeated), base.Estimate, repeated.Estimate, base.Tools, repeated.Tools)
	if final(repeated) >= final(base) || repeated.Estimate <= base.Estimate || repeated.Tools <= base.Tools {
		t.Fatal("negative control must shrink only the final request")
	}
	if !releaseRegression(base, repeated, true) || !releaseRegression(base, base, false) || releaseRegression(base, base, true) {
		t.Fatal("wrong regression classification")
	}
}

func releaseRegression(base, candidate domain.TurnReport, factsPreserved bool) bool {
	return !factsPreserved || candidate.Outcome != base.Outcome || candidate.Tools > base.Tools || candidate.Estimate > base.Estimate
}

// Each sample gets its own store and local provider. Only the send is
// timed. Verify the stored rows and provider inputs outside the timer.
type releaseSend struct {
	send  func() chat.SendOutcome
	check func(chat.SendOutcome, domain.TurnReport)
}

func BenchmarkRelease(b *testing.B) {
	for _, name := range []string{"restart-chat", "restart-agent", "attachment", "fallback", "interrupted", "delegation"} {
		b.Run(name, func(b *testing.B) {
			var samples []int64
			var reports []domain.TurnReport
			for i := -1; i < b.N; i++ {
				b.StopTimer()
				var report domain.TurnReport
				ctx := domain.WithTurnObserver(b.Context(), func(r domain.TurnReport) { report = r })
				var turn releaseSend
				switch name {
				case "restart-chat", "restart-agent":
					f, id := compactedFixture(b, name == "restart-chat")
					turn = releaseSend{func() chat.SendOutcome { return f.send(ctx, id) }, func(out chat.SendOutcome, _ domain.TurnReport) { f.check(b, id, out) }}
				case "attachment":
					turn = attachmentTurn(b, ctx)
				case "fallback", "interrupted":
					turn = streamTurn(b, ctx, name == "interrupted")
				case "delegation":
					turn = delegationTurn(b, ctx)
				}
				if i >= 0 {
					b.StartTimer()
				}
				start := time.Now()
				out := turn.send()
				elapsed := time.Since(start)
				b.StopTimer()
				turn.check(out, report)
				if i >= 0 {
					samples = append(samples, elapsed.Microseconds())
					reports = append(reports, report)
				}
			}
			reportPercentiles(b, "", samples)
			reportWork(b, reports)
		})
	}
}

func attachmentTurn(b *testing.B, ctx context.Context) releaseSend {
	f := newTurnFixture(b, turnCase{chat: true})
	const id = "attachment"
	f.seed(b, id)
	file, err := f.db.StageAttachment(ctx, id, 0, "evidence.txt", 4, 8, strings.NewReader("blue"))
	if err != nil {
		b.Fatal(err)
	}
	ctx = store.WithAttachmentSend(ctx, store.AttachmentSend{ID: "submission", Text: "question", Files: []string{file.ID}, MaxFile: 4, MaxMessage: 8})
	f.validate = true
	f.checkRequest = func(msgs []providers.ChatMessage, _ int) bool {
		last := msgs[len(msgs)-1].Content
		return strings.Contains(last, file.ID) && strings.Contains(last, "evidence.txt") && !strings.Contains(last, "blue")
	}
	return releaseSend{
		func() chat.SendOutcome { return f.send(ctx, id) },
		func(out chat.SendOutcome, _ domain.TurnReport) {
			f.check(b, id, out)
			if len(out.Rows[0].Attachments) != 1 || out.Rows[0].Content != "question" {
				b.Fatal("attachment changed the transcript")
			}
		},
	}
}

func streamTurn(b *testing.B, ctx context.Context, interrupted bool) releaseSend {
	f := newTurnFixture(b, turnCase{chat: true, stream: true})
	const id = "stream"
	f.seed(b, id)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.rounds.Add(1)
		if interrupted {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":40}}}`+"\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`)
	}))
	b.Cleanup(srv.Close)
	f.provider.BaseURL = srv.URL
	return releaseSend{
		func() chat.SendOutcome { return f.send(ctx, id) },
		func(out chat.SendOutcome, r domain.TurnReport) {
			if f.rounds.Load() != 1 || r.Rounds != 1 || r.Usage.Input.Value != 100 || r.Usage.Output.Value != 10 {
				b.Fatal("wrong stream accounting", r)
			}
			if interrupted {
				if out.Err == nil || r.Outcome == domain.Success || len(out.Rows) != 1 || r.Usage.Cached.Value != 40 || r.Phases[domain.FirstAnswer].Calls != 1 {
					b.Fatal("interrupted stream accepted", out, r)
				}
			} else {
				f.check(b, id, out)
				if r.Phases[domain.FirstAnswer].Calls != 0 {
					b.Fatal("JSON fallback reported as a stream")
				}
			}
			usage, err := f.db.ChatUsage(ctx, id)
			if err != nil || usage.Current.Usage != r.Usage || (usage.Last == nil) != interrupted {
				b.Fatal("incorrect durable usage", usage, err)
			}
		},
	}
}

// Route on the current request rather than the child's scheduling order.
func delegationTurn(b *testing.B, ctx context.Context) releaseSend {
	f := newTurnFixture(b, turnCase{})
	const id = "delegate"
	f.seed(b, id)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.rounds.Add(1)
		var req struct{ Messages []providers.ChatMessage }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			http.Error(w, "bad fixture request", http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		msg := providers.ChatMessage{Role: "assistant", Content: "the review: three flaws"}
		finish := "stop"
		var command string
		switch {
		case last.Role == "user" && strings.Contains(last.Content, "question"):
			command = "karta delegate run --agent reviewer -- inspect"
		case last.Role == "tool" && last.ToolCallID == "start":
			for _, word := range strings.Fields(last.Content) {
				if strings.HasPrefix(word, "exec-child-") {
					command = "karta delegate wait " + word + " --timeout 10"
				}
			}
			if command == "" {
				http.Error(w, "missing child", http.StatusBadRequest)
				return
			}
		case last.Role == "tool" && strings.Contains(last.Content, msg.Content):
			msg.Content = "Confirmed three flaws."
		case last.Role != "user" || !strings.Contains(last.Content, "inspect"):
			http.Error(w, "missing review", http.StatusBadRequest)
			return
		}
		if command != "" {
			call := providers.ChatToolCall{ID: "start", Type: "function"}
			if last.Role == "tool" {
				call.ID = "wait"
			}
			call.Function.Name = "bash"
			call.Function.Arguments = fmt.Sprintf(`{"command":%q,"description":"review"}`, command)
			msg.ToolCalls = []providers.ChatToolCall{call}
			msg.Content = ""
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": msg, "finish_reason": finish}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 10}}); err != nil {
			b.Error(err)
		}
	}))
	b.Cleanup(srv.Close)
	f.provider.BaseURL = srv.URL
	f.engine = einohand.New(einohand.Deps{Providers: f, Store: f.db, Bus: f.bus, Delegation: einohand.Delegation{MaxDepth: 1, MaxChildren: 1},
		Snapshot: func() registry.Snapshot {
			return registry.Snapshot{Agents: map[string]registry.AgentSpec{"reviewer": {Name: "reviewer", Description: "Review the plan"}}}
		}})
	wireResearchPath(f.service, nil, f.engine, f.db, false)
	return releaseSend{
		func() chat.SendOutcome { return f.send(ctx, id) },
		func(out chat.SendOutcome, r domain.TurnReport) {
			if out.Err != nil || r.Outcome != domain.Success || f.rounds.Load() != 4 || r.Rounds != 4 || r.Tools != 2 || r.Usage.Input.Value != 400 || len(out.Rows) == 0 || out.Rows[len(out.Rows)-1].Content != "Confirmed three flaws." {
				b.Fatal("lost delegated evidence", out, r)
			}
		},
	}
}
