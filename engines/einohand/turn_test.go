package einohand

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

type waitingShell struct {
	entered chan struct{}
}

func (waitingShell) Name() string    { return ShellInner }
func (waitingShell) Def() domain.Def { return domain.Def{Name: ShellInner, Description: "fixture"} }
func (s waitingShell) Exec(ctx context.Context, _ string) domain.Result {
	close(s.entered)
	<-ctx.Done()
	return domain.Result{Err: ctx.Err()}
}

func TestTurnOverlappingSessions(t *testing.T) {
	shell := waitingShell{entered: make(chan struct{})}
	h := newHarness(t)
	h.tools = []domain.Tool{shell}
	h.runDir = func(id string) string { return filepath.Join(t.TempDir(), id) }
	h.perRun = &scriptQueue{queue: [][]scriptStep{{toolStep("call", "fixture")}, {{text: "answer"}}}}
	engine := h.start()
	reports := make(chan domain.TurnReport, 2)
	ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { reports <- r })
	start := func(id string) <-chan domain.TimelineEvent {
		events, err := engine.RunGoal(ctx, domain.GoalRequest{SessionID: id, Model: "fake/m", Goal: "question"})
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	interrupted := start("interrupted")
	<-shell.entered
	drain(t, start("successful"))
	if err := engine.Cancel(ctx, "interrupted"); err != nil {
		t.Fatal(err)
	}
	drain(t, interrupted)
	if len(reports) != 2 {
		t.Fatalf("got %d reports", len(reports))
	}
	a, b := <-reports, <-reports
	if a.ID == b.ID || a.Outcome != domain.Success || b.Outcome != domain.Cancelled || a.Tools != 0 || b.Tools != 1 || a.Rounds != 1 || b.Rounds != 1 {
		t.Fatal(a, b)
	}
	for _, span := range b.Spans {
		if span.Phase == domain.ToolCall {
			if span.Outcome != domain.Cancelled || span.Elapsed <= 0 || span.Round != 1 || span.Tool != 1 {
				t.Fatal(span)
			}
			return
		}
	}
	t.Fatal("missing interrupted tool")
}

func TestTurnWireUsage(t *testing.T) {
	for _, tc := range []struct {
		name, usage string
		reports     uint64
	}{
		{"absent", "", 0},
		{"zero", `,"usage":{"prompt_tokens":0,"completion_tokens":0,"prompt_tokens_details":{"cached_tokens":0}}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}]%s}`, tc.usage)
			}))
			defer srv.Close()
			h := newHarness(t)
			h.providers.prov = &providers.Provider{Name: "fixture", BaseURL: srv.URL}
			h.engine = New(Deps{Providers: h.providers, Store: h.st})
			var report domain.TurnReport
			events, err := h.run(domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r }), "question")
			if err != nil {
				t.Fatal(err)
			}
			drain(t, events)
			if report.Outcome != domain.Success || report.Usage.Input.Reports != tc.reports || report.Usage.Output.Reports != tc.reports || report.Usage.Cached.Reports != tc.reports {
				t.Fatal(report)
			}
		})
	}
}

func TestTurnCheckpointUsage(t *testing.T) {
	h := meteredHarness(t, 1, toolStep("call", "true"), scriptStep{text: "finish"}, scriptStep{text: "answer"})
	var report domain.TurnReport
	events, err := h.run(domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r }), "question")
	if err != nil {
		t.Fatal(err)
	}
	drain(t, events)
	if report.Rounds != 3 || report.Usage.Input.Value != 30 || report.Usage.Output.Value != 15 || report.Usage.Cached.Reports != 0 || report.Phases[domain.FirstAnswer].Calls != 0 {
		t.Fatal(report)
	}
}
