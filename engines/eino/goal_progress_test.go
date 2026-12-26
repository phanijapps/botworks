package eino

import (
	"encoding/json"
	"testing"

	"zbot/zh/domain"
)

func TestGoalProgressReplaysConcurrentApprovedFindings(t *testing.T) {
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"progress root": {{toolCall: "delegate_researcher", args: `{"task":"first finding"}`, extra: []fakeGenStep{{toolCall: "delegate_planner", args: `{"task":"second finding"}`}}}, {content: "done"}},
		"first finding": {{content: "first provisional result"}}, "second finding": {{content: "second provisional result"}},
	}}
	a := newADKDelegating(t, g, agentSnap)
	a.SetParallelLimit(2)
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "progress", Goal: "progress root", Model: "prov/m1"}))
	var latest *domain.GoalProgress
	for _, event := range events {
		if event.GoalProgress != nil {
			latest = event.GoalProgress
		}
	}
	if latest == nil || len(latest.Findings) != 2 || latest.Findings[0].ExecutionID == latest.Findings[1].ExecutionID {
		t.Fatalf("concurrent findings: %+v", latest)
	}
	for _, finding := range latest.Findings {
		if finding.Status != "provisional" || finding.Agent == "" {
			t.Fatalf("unattributed finding: %+v", finding)
		}
	}
	row, err := a.st.LatestEventOfKind("progress", string(domain.EventGoalProgress))
	if err != nil || row == nil {
		t.Fatalf("missing replay: %v", err)
	}
	var replay domain.TimelineEvent
	if err := json.Unmarshal([]byte(row.Payload), &replay); err != nil || replay.GoalProgress == nil || replay.GoalProgress.Revision != latest.Revision || len(replay.GoalProgress.Findings) != 2 {
		t.Fatalf("bad replay: %+v %v", replay.GoalProgress, err)
	}
}

func TestGoalProgressExcludesDeniedAndShowsUnresolved(t *testing.T) {
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"progress denied": {{toolCall: "delegate_researcher", args: `{"task":"child-task","step_id":"source"}`}, {content: "partial"}},
		"child-task":      {{content: "BLOCKME private output"}},
	}}
	a := newADKDelegating(t, g, agentSnap)
	a.SetHookRunner(blockingHook{})
	events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "progress-denied", Goal: "progress denied", Model: "prov/m1", PlanSteps: []domain.IntentPlanStep{{ID: "source", Task: "Check source", Agent: "researcher", AcceptanceCriteria: []string{"Cite source"}}}}))
	var latest *domain.GoalProgress
	for _, event := range events {
		if event.GoalProgress != nil {
			latest = event.GoalProgress
		}
	}
	if latest == nil || len(latest.Findings) != 0 || len(latest.Unresolved) != 1 || latest.Unresolved[0].Status == "unverified" {
		t.Fatalf("denied or unresolved state: %+v", latest)
	}
}
