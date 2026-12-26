package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/wardtest"
	"zbot/zh/domain"
)

type adaptiveShell struct{ launches atomic.Int32 }

func (s *adaptiveShell) Def() domain.Def { return domain.Def{Name: "shell"} }
func (s *adaptiveShell) Exec(ctx context.Context, _ string) domain.Result {
	job := domain.ManagedProcessFrom(ctx)
	if job == nil {
		return domain.Result{Err: fmt.Errorf("unexpected foreground dispatch")}
	}
	if err := job.Start(ctx, func() error { s.launches.Add(1); return nil }); err != nil {
		return domain.Result{Err: err}
	}
	if err := job.Started(); err != nil {
		return domain.Result{Err: err}
	}
	job.Progress(16)
	job.Waited(nil, nil)
	return domain.Result{Output: "report verified"}
}

func TestAdaptiveExecution(t *testing.T) {
	const id = "adaptive"
	const question = "What is the corrected Harbor launch date?"
	const answer = "The Harbor report and May 22 correction say July. The August risk remains."
	f := newTurnFixture(t, turnCase{})
	spec := registry.AgentSpec{Name: "new-observer", Type: registry.AgentWard, Ward: recallWard, MemoryRecallLimit: 8}
	if err := f.db.CreateResearchSession(id, "fixture", spec.Name, spec.Ward); err != nil {
		t.Fatal(err)
	}
	f.seed(t, id)
	seedFocusHistory(t, f, id)
	vault, err := wardtest.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	host := vault.NewHost()
	if _, err := host.(interface {
		Create(context.Context, string, string) (*domain.WardView, error)
	}).Create(t.Context(), recallWard, "research"); err != nil {
		t.Fatal(err)
	}
	prep := fixtureRecall(t)
	prep.EnsureWard = func(context.Context, string, string) error { return nil }
	shell := &adaptiveShell{}
	f.engine = einohand.New(einohand.Deps{
		Providers: f, Store: f.db, Bus: f.bus, ContextPolicyFor: f.policy, RunPrep: prep,
		Snapshot: func() registry.Snapshot {
			return registry.Snapshot{Agents: map[string]registry.AgentSpec{spec.Name: spec}}
		},
		WardHost: func(string) domain.WardHost { return host },
		Tools:    listProv{tools: []domain.Tool{shell}}, MaxSteps: 2,
		InputBudget: func(string, string) int { return 128000 },
	})
	const command = `karta job run --json '{"command":"printf verified"}'`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []providers.ChatMessage
			Stream   bool
			Tools    []json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) == 0 {
			http.Error(w, "invalid input", 400)
			return
		}
		n := f.rounds.Add(1)
		last := input.Messages[len(input.Messages)-1].Content
		var history []providers.ChatMessage
		var recalled bool
		for _, m := range input.Messages {
			history = append(history, m)
			if sharedEvidence(m.Content) && strings.Contains(m.Content, recallPrivate) {
				recalled = true
			}
			if m.Role == "user" && m.Content == question {
				break
			}
		}
		var body strings.Builder
		for _, m := range history {
			body.WriteString(m.Content)
		}
		required := strings.Contains(body.String(), focusRule) && strings.Contains(body.String(), focusSource) && strings.Contains(body.String(), focusCorrection) && !strings.Contains(body.String(), "private child")
		if !recalled || !required || (n == 1 && !focusEvidence(history, question, false)) {
			t.Errorf("round %d recalled=%t required=%t, %d messages, omitted=%d", n, recalled, required, len(history), strings.Count(body.String(), "optional report omitted"))
			http.Error(w, "lost authorized recall or history", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch n {
		case 1, 2:
			line := command
			if n == 1 {
				line += " && echo extra"
			} else if !strings.Contains(last, "one karta command") {
				t.Errorf("last=%q", last[:min(300, len(last))])
				http.Error(w, "missing correction", 400)
				return
			}
			args, _ := json.Marshal(map[string]string{"command": line, "description": "Verify the report"})
			fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call-%d","type":"function","function":{"name":"bash","arguments":%q}}]},"finish_reason":"tool_calls"}]}`, n, string(args))
		case 3:
			if !strings.Contains(last, "report verified") {
				t.Errorf("last=%q", last[:min(300, len(last))])
				http.Error(w, "missing report verification", 400)
				return
			}
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"decision\":\"finish\"}"},"finish_reason":"stop"}]}`)
		case 4:
			if !input.Stream || len(input.Tools) != 0 {
				http.Error(w, "expected final stream", 400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n", answer)
		default:
			http.Error(w, "extra model request", 400)
		}
	}))
	t.Cleanup(srv.Close)
	f.provider.BaseURL = srv.URL
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	sub := f.bus.Subscribe(ctx, id)
	var report domain.TurnReport
	ctx = domain.WithTurnObserver(ctx, func(r domain.TurnReport) { report = r })
	out, err := f.engine.RunGoal(ctx, domain.GoalRequest{SessionID: id, Agent: spec.Name, Goal: question, Model: "fixture/model"})
	if err != nil {
		t.Fatal(err)
	}
	for range out {
	}
	if report.Outcome != domain.Success || report.Rounds != 4 || report.Tools != 2 || shell.launches.Load() != 1 {
		t.Fatal(report.Outcome, report.Rounds, report.Tools, shell.launches.Load())
	}
	var previews, completed int
	for len(sub.Events()) > 0 {
		evt := <-sub.Events()
		if evt.AgentAnswer != nil && evt.AgentAnswer.Content == answer {
			previews++
		}
		if evt.ManagedJob != nil && evt.ManagedJob.Status == domain.JobSucceeded && evt.ManagedJob.OutputBytes == 16 {
			completed++
		}
	}
	rows, err := f.db.Replay(id, 0, 1000)
	if err != nil || rows[len(rows)-1].Content != answer || previews != 1 || completed != 1 {
		t.Fatal("missing final answer, preview or job", err, previews, completed)
	}
	for _, row := range rows {
		if strings.Contains(row.ToolCalls, "printf verified") || strings.Contains(row.Content, "report verified") {
			t.Fatal("private job data persisted in conversation")
		}
	}
	t.Logf("rounds=%d tools=%d estimate=%d launches=%d", report.Rounds, report.Tools, report.Estimate, shell.launches.Load())
}
