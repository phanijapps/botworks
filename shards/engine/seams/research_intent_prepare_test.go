package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"zbot/shard/engine/store"

	"testing"
	"zbot/shard/engine/intent"
	"zbot/zh/domain"
)

func TestPrepareResearchIntentFirstContinuationAndLegacy(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := db.PrepareResearchIntent("new", "first goal")
	if err != nil || !p.Research || !p.Owner || p.Goal != "first goal" || p.Analysis != nil {
		t.Fatalf("first: %t %t %q %+v %v", p.Research, p.Owner, p.Goal, p.Analysis, err)
	}
	p, err = db.PrepareResearchIntent("new", "follow-up")
	if err != nil || !p.Research || p.Owner || p.Goal != "first goal" || p.Analysis != nil {
		t.Fatalf("continuation: %t %t %q %+v %v", p.Research, p.Owner, p.Goal, p.Analysis, err)
	}
	root, err := db.EnsureSession("old", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Append(store.Message{ID: "old-goal", SessionID: "old", ExecutionID: root, Role: "user", Content: "historic purpose"}); err != nil {
		t.Fatal(err)
	}
	p, err = db.PrepareResearchIntent("old", "different follow-up")
	if err != nil || !p.Research || p.Owner || p.Goal != "" {
		t.Fatalf("legacy: %t %t %q %v", p.Research, p.Owner, p.Goal, err)
	}
	if _, err = db.EnsureSession("chat", "chat"); err != nil {
		t.Fatal(err)
	}
	p, err = db.PrepareResearchIntent("chat", "hello")
	if err != nil || p.Research {
		t.Fatalf("chat: %t %v", p.Research, err)
	}
}

func TestPrepareResearchIntentCleansFailedOversizedFirstClaim(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.PrepareResearchIntent("new", strings.Repeat("x", 65537)); err == nil {
		t.Fatal("oversized first goal accepted")
	}
	original, err := db.ResearchIntent("new")
	if err != nil || original != nil {
		t.Fatalf("failed claim retained: %+v %v", original, err)
	}
	status, _, err := db.ExecutionResult("exec-root-new")
	if err != nil || status == "running" {
		t.Fatalf("ghost execution: %q %v", status, err)
	}
	p, err := db.PrepareResearchIntent("new", "valid goal")
	if err != nil || !p.Research || !p.Owner || p.Goal != "valid goal" {
		t.Fatalf("new first goal: %t %t %q %v", p.Research, p.Owner, p.Goal, err)
	}
}

type intentFixtureCompleter struct{ calls int }

func (f *intentFixtureCompleter) Complete(context.Context, string, string, string, string) (string, error) {
	f.calls++
	return `{"primary_intent":"research-task","hidden_intents":[],"solution_path":"Investigate the original task","complexity":"M","recommended_skills":[],"recommended_agents":[],"recommended_mcp_tools":[],"ward_recommendation":{"action":"create_new","ward_name":"research","reason":"domain"},"execution_strategy":{"approach":"simple","explanation":"one task"}}`, nil
}

type intentFixtureEngine struct {
	db       *store.Store
	requests []domain.GoalRequest
}

func (f *intentFixtureEngine) Name() string { return "fixture" }
func (f *intentFixtureEngine) RunGoal(_ context.Context, req domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	f.requests = append(f.requests, req)
	root, err := f.db.EnsureSession(req.SessionID, "research")
	if err != nil {
		return nil, err
	}
	_, err = f.db.Append(store.Message{ID: fmt.Sprintf("goal-%d", len(f.requests)), SessionID: req.SessionID, ExecutionID: root, Role: "user", Content: req.Goal})
	if err != nil {
		return nil, err
	}
	c := make(chan domain.TimelineEvent, 1)
	c <- domain.TimelineEvent{SessionID: req.SessionID, Kind: domain.EventSession}
	close(c)
	return c, nil
}
func (f *intentFixtureEngine) Resume(context.Context, string, domain.UserInput) (<-chan domain.TimelineEvent, error) {
	return nil, errors.New("unused")
}
func (f *intentFixtureEngine) Cancel(context.Context, string) error               { return nil }
func (f *intentFixtureEngine) IsLive(string) bool                                 { return false }
func (f *intentFixtureEngine) Steer(context.Context, string, string) (int, error) { return 0, nil }

func TestResearchIntentEndToEndAcrossContinuationAndRestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	completer := &intentFixtureCompleter{}
	engine := &intentFixtureEngine{db: db}
	makeWrapper := func(db *store.Store) *intent.Wrapper {
		return &intent.Wrapper{Engine: engine, Analyzer: &intent.Analyzer{Completer: completer}, Cfg: intent.Config{
			Enabled: true, BindModel: func(context.Context, string) (string, string, error) { return "fingerprint", "cloud", nil },
			PrepareResearchIntent: func(sid, goal string) (bool, bool, string, *domain.IntentAnalysisPayload, error) {
				out, err := db.PrepareResearchIntent(sid, goal)
				return out.Research, out.Owner, out.Goal, out.Analysis, err
			},
			CommitOriginalAnalysis: func(goal string, ev domain.TimelineEvent) error {
				if err := db.AppendResearchAnalysis(goal, ev); err != nil {
					return err
				}
				state, err := db.ResearchIntent(ev.SessionID)
				if err != nil {
					return fmt.Errorf("read published analysis state: %w", err)
				}
				if state == nil || state.EventID != ev.ID || state.Availability != "available" {
					return fmt.Errorf("published analysis lacks committed original state: %+v", state)
				}
				return nil
			},
			BeginAnalysis: func(sid, goal, _ string) string {
				id, e := db.CreateAnalysisExecution(sid, "intent-analyst", goal)
				if e != nil {
					t.Error(e)
				}
				return id
			},
			Emit: func(ev domain.TimelineEvent) {
				payload, e := json.Marshal(map[string]any{"intent_analysis": ev.IntentAnalysis})
				if e != nil {
					t.Error(e)
				}
				if e = db.AppendEvent(store.Event{ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: string(payload)}); e != nil {
					t.Error(e)
				}
			},
		}}
	}
	run := func(w *intent.Wrapper, goal string) {
		ch, e := w.RunGoal(t.Context(), domain.GoalRequest{SessionID: "research", Goal: goal, Model: "p/m"})
		if e != nil {
			t.Fatal(e)
		}
		for range ch {
		}
	}
	w := makeWrapper(db)
	run(w, "Research the original question")
	run(w, "Focus on the second issue")
	if completer.calls != 1 {
		t.Fatalf("analyst calls=%d", completer.calls)
	}
	original, err := db.ResearchIntent("research")
	if err != nil || original == nil || original.Availability != "available" || original.EventID == "" {
		t.Fatalf("original: %+v %v", original, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	engine.db = db
	w = makeWrapper(db)
	run(w, "Finish the report")
	if completer.calls != 1 {
		t.Fatalf("analyst repeated after restart: %d", completer.calls)
	}
	history, err := db.Events("research", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	completed, bypassed := 0, 0
	for _, event := range history {
		if event.Kind == string(domain.EventAnalysisCompleted) {
			completed++
		}
		if event.Kind == string(domain.EventAnalysisBypassed) {
			bypassed++
		}
	}
	if completed != 1 || bypassed != 2 {
		t.Fatalf("analysis event history: completed=%d bypassed=%d", completed, bypassed)
	}
	last := engine.requests[len(engine.requests)-1]
	if last.Goal != "Finish the report" || !strings.Contains(last.SystemPrompt, "Research the original question") || !strings.Contains(last.SystemPrompt, "research-task") {
		t.Fatalf("continuation lost purpose: %+v", last)
	}
	if len(last.PlanSteps) != 0 || len(last.ModelAssignments) != 0 {
		t.Fatal("historical executable plan was replayed")
	}
}
