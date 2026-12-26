package eino

import (
	"strings"
	"testing"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestRequirementAssessmentChecksApprovedExcerptsAndGaps(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("assess", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "goal-assess", SessionID: "assess", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt("assess", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		id, view string
		allowed  bool
	}{{"allowed", "Official source reports 417 units.", true}, {"second", "Other source reports 401 units.", true}, {"denied", "PRIVATE-SENTINEL source evidence", false}} {
		_, err := a.st.Append(store.Message{ID: item.id, SessionID: "assess", ExecutionID: root, Role: "tool", ToolName: "search", Content: item.view})
		if err != nil {
			t.Fatal(err)
		}
		if err := a.st.SaveDelegationView(item.id, item.view, item.allowed); err != nil {
			t.Fatal(err)
		}
	}
	in := runInput{sessionID: "assess", execID: root, attemptID: &attempt}
	events := make(chan domain.TimelineEvent, 20)
	in.initializeGoalControllers(a, events, []domain.IntentPlanStep{{ID: "source", Task: "Source", AcceptanceCriteria: []string{"Cite source"}}})
	if err := in.plan.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	list := goalEvidenceTool{in: in, adapter: a}.Exec(t.Context(), `{}`)
	if list.Err != nil || !strings.Contains(list.Output, "allowed") || strings.Contains(list.Output, "PRIVATE-SENTINEL") {
		t.Fatalf("unsafe list: %+v", list)
	}
	assess := goalAssessmentTool{in: in, adapter: a}
	bad := assess.Exec(t.Context(), `{"step_id":"source","criterion":"Cite source","status":"supported","evidence":[{"id":"denied","excerpt":"PRIVATE-SENTINEL"}]}`)
	if bad.Err == nil {
		t.Fatal("denied source accepted")
	}
	bad = assess.Exec(t.Context(), `{"step_id":"source","criterion":"Cite source","status":"supported","evidence":[{"id":"allowed","excerpt":"invented unrelated excerpt"}]}`)
	if bad.Err == nil {
		t.Fatal("invented excerpt accepted")
	}
	good := assess.Exec(t.Context(), `{"step_id":"source","criterion":"Cite source","status":"supported","evidence":[{"id":"allowed","excerpt":"source reports 417"}]}`)
	if good.Err != nil || good.AfterApproval == nil {
		t.Fatalf("valid assessment: %+v", good)
	}
	if !in.progress.hasUnverifiedRequirements() {
		t.Fatal("assessment applied before approval")
	}
	if _, err := good.AfterApproval(); err != nil {
		t.Fatal(err)
	}
	if !in.progress.hasUnverifiedRequirements() {
		t.Fatal("excerpt provenance was mistaken for factual verification")
	}
	if got := in.progress.state.Unresolved[0]; got.Status != "evidence_attached" || len(got.EvidenceRefs) != 1 || got.EvidenceRefs[0] != "allowed" {
		t.Fatalf("assessment: %+v", got)
	}
	conflict := assess.Exec(t.Context(), `{"step_id":"source","criterion":"Cite source","status":"conflicting","evidence":[{"id":"allowed","excerpt":"source reports 417"}]}`)
	if conflict.Err == nil {
		t.Fatal("one source cannot demonstrate a conflict")
	}
	missing := assess.Exec(t.Context(), `{"step_id":"source","criterion":"Cite source","status":"missing"}`)
	if missing.Err != nil {
		t.Fatal(missing.Err)
	}
	if _, err := missing.AfterApproval(); err != nil {
		t.Fatal(err)
	}
	if !in.progress.hasUnverifiedRequirements() || in.progress.state.Unresolved[0].Status != "missing" {
		t.Fatal("missing requirement treated as satisfied")
	}
	if err := in.plan.transition(t.Context(), "source", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.transition(t.Context(), "source", "completed", "", "root"); err != nil {
		t.Fatal(err)
	}
	conflict = assess.Exec(t.Context(), `{"step_id":"source","criterion":"Cite source","status":"conflicting","evidence":[{"id":"allowed","excerpt":"source reports 417"},{"id":"second","excerpt":"source reports 401"}]}`)
	if conflict.Err != nil {
		t.Fatal(conflict.Err)
	}
	if _, err := conflict.AfterApproval(); err != nil {
		t.Fatal(err)
	}
	if _, err := good.AfterApproval(); err == nil {
		t.Fatal("unresolved conflict was overwritten by an attachment")
	}
	if in.progress.state.Unresolved[0].Status != "conflicting" || !in.progress.hasUnverifiedRequirements() {
		t.Fatal("conflict was not retained")
	}
}

func TestRequirementGuardSurvivesProgressPersistenceFailure(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("progress-error", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.DB().Exec(`CREATE TRIGGER reject_goal_progress BEFORE INSERT ON timeline_events WHEN NEW.kind = 'goal_progress' BEGIN SELECT RAISE(FAIL, 'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: "progress-error", execID: root, partial: &partialOutcome{}}
	events := make(chan domain.TimelineEvent, 20)
	in.initializeGoalControllers(a, events, []domain.IntentPlanStep{{ID: "one", Task: "Work", AcceptanceCriteria: []string{"An actual source"}}})
	if err := in.plan.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.transition(t.Context(), "one", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.transition(t.Context(), "one", "completed", "", "root"); err != nil {
		t.Fatal(err)
	}
	finalizePlan(t.Context(), in, func(domain.TimelineEventKind, string) {})
	if completionStatus(in) != "partial" {
		t.Fatal("failed progress persistence removed the requirement guard")
	}
}

func TestPlanRevisionCannotEraseAcceptanceCriteria(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("preserve-criteria", "research")
	if err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: "preserve-criteria", execID: root, partial: &partialOutcome{}}
	in.initializeGoalControllers(a, make(chan domain.TimelineEvent, 20), []domain.IntentPlanStep{{ID: "one", Task: "Work", AcceptanceCriteria: []string{"Use evidence"}}})
	if err := in.plan.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.revise(t.Context(), []domain.IntentPlanStep{{ID: "one", Task: "Work", AcceptanceCriteria: []string{}}}); err == nil {
		t.Fatal("criteria erased")
	}
	if err := in.plan.revise(t.Context(), []domain.IntentPlanStep{{ID: "new", Task: "Replace", AcceptanceCriteria: []string{}}}); err == nil {
		t.Fatal("required step removed")
	}
	if !in.plan.hasCriteria() {
		t.Fatal("original criteria lost")
	}
}
