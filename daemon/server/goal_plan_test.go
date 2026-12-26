package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"zbot/daemon/server/apigen"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestGoalPlanStateAndReplayCompatibility(t *testing.T) {
	url, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("plan-session", "research")
	if err != nil {
		t.Fatal(err)
	}
	code, state := getJSON(t, url+"/api/sessions/plan-session/state")
	if code != http.StatusOK || state["goal_plan"] != nil {
		t.Fatalf("legacy session should not invent a plan: %d %v", code, state)
	}
	plan := domain.GoalPlan{ExecutionID: root, Revision: 1, Steps: []domain.GoalPlanStep{{ID: "research", Task: "Research", DependsOn: []string{}, AcceptanceCriteria: []string{"Evidence"}, Status: "pending"}}}
	persist := func(id string, kind domain.TimelineEventKind) {
		t.Helper()
		payload, err := json.Marshal(domain.TimelineEvent{GoalPlan: &domain.GoalPlanEvent{Plan: plan, StepID: "research"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AppendEvent(store.Event{ID: id, SessionID: "plan-session", ExecutionID: root, Kind: string(kind), Payload: string(payload)}); err != nil {
			t.Fatal(err)
		}
	}
	persist("plan-created", domain.EventPlanCreated)
	plan.Revision++
	plan.Steps[0].Status = "running"
	persist("plan-started", domain.EventPlanStepStarted)
	code, state = getJSON(t, url+"/api/sessions/plan-session/state")
	if code != http.StatusOK || state["goal_plan"].(map[string]any)["revision"] != float64(2) {
		t.Fatalf("latest plan snapshot missing: %d %v", code, state)
	}
	s := New(nil, nil, nil, nil, nil, nil, db, nil, nil, nil, nil, "test")
	replay, err := s.dbSessionEvents("plan-session", "", 20)
	if err != nil || len(replay) != 2 || replay[1].GoalPlan == nil || replay[1].GoalPlan.Plan.Steps[0].Status != "running" {
		t.Fatalf("plan replay: %+v, %v", replay, err)
	}
	progress := domain.GoalProgress{ExecutionID: root, Revision: 2, Findings: []domain.ProvisionalFinding{{ExecutionID: "child", Agent: "researcher", Summary: "finding", Status: "provisional"}}, Unresolved: []domain.UnresolvedRequirement{{StepID: "research", Criterion: "Evidence", Status: "running"}}}
	body, _ := json.Marshal(domain.TimelineEvent{GoalProgress: &progress})
	if err := db.AppendEvent(store.Event{ID: "progress", SessionID: "plan-session", ExecutionID: root, Kind: string(domain.EventGoalProgress), Payload: string(body)}); err != nil {
		t.Fatal(err)
	}
	code, state = getJSON(t, url+"/api/sessions/plan-session/state")
	if code != http.StatusOK || state["goal_progress"].(map[string]any)["revision"] != float64(2) {
		t.Fatalf("progress snapshot: %d %v", code, state)
	}
	replay, err = s.dbSessionEvents("plan-session", "", 20)
	if err != nil || len(replay) != 3 || replay[2].GoalProgress == nil || len(replay[2].GoalProgress.Findings) != 1 {
		t.Fatalf("progress replay: %+v %v", replay, err)
	}
}

func TestGoalStateExplainsSynthesisContextLimit(t *testing.T) {
	_, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("limit-session", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := db.Append(store.Message{ID: "limit-goal", SessionID: "limit-session", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := db.BeginGoalAttempt("limit-session", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 129; i++ {
		id := fmt.Sprintf("limit-source-%d", i)
		if _, err := db.Append(store.Message{ID: id, SessionID: "limit-session", ExecutionID: root, Role: "tool", ToolName: "search", Content: "raw"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDelegationView(id, "approved", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.FinishGoalAttempt(attempt, "failed"); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: db, synthesis: &retryStub{}}
	var state apigen.SessionState
	if err := s.loadGoalState(t.Context(), "limit-session", &state); err != nil {
		t.Fatal(err)
	}
	if state.SynthesisCandidate == nil || state.SynthesisCandidate.UnavailableReason == nil || *state.SynthesisCandidate.UnavailableReason != apigen.ContextLimit {
		t.Fatalf("missing explicit limit: %+v", state.SynthesisCandidate)
	}
}

func TestGoalStateExplainsUnsupportedSynthesisEncoding(t *testing.T) {
	_, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("encoding-session", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := db.Append(store.Message{ID: "encoding-goal", SessionID: "encoding-session", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := db.BeginGoalAttempt("encoding-session", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append(store.Message{ID: "encoding-source", SessionID: "encoding-session", ExecutionID: root, Role: "tool", ToolName: "search", Content: "raw"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDelegationView("encoding-source", "prefix\xffsuffix", true); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishGoalAttempt(attempt, "failed"); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: db, synthesis: &retryStub{reuseErr: store.ErrSynthesisEncoding}}
	var state apigen.SessionState
	if err := s.loadGoalState(t.Context(), "encoding-session", &state); err != nil {
		t.Fatal(err)
	}
	if state.SynthesisCandidate == nil || state.SynthesisCandidate.UnavailableReason == nil || *state.SynthesisCandidate.UnavailableReason != apigen.UnsupportedEncoding {
		t.Fatalf("missing encoding limit: %+v", state.SynthesisCandidate)
	}
}
