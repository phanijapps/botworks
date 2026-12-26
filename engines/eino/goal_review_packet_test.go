package eino

import (
	"testing"
	"time"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestEvidenceReviewPacketRequiresCompleteApprovedWork(t *testing.T) {
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("review-packet", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.ClaimResearchIntent("review-packet", "Find the fact. Cite the reported value"); err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "review-goal", SessionID: "review-packet", ExecutionID: root, Role: "user", Content: "Find the fact. Cite the reported value"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt("review-packet", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"url":"https://example.invalid/"}`
	calls := `[{"id":"review-call","function":{"name":"karta_fetch_url","arguments":"{\"url\":\"https://example.invalid/\"}"}}]`
	if _, err = a.st.Append(store.Message{ID: "review-intent", SessionID: "review-packet", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: calls}); err != nil {
		t.Fatal(err)
	}
	_, err = a.st.Append(store.Message{ID: "source", SessionID: "review-packet", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "review-call", Content: "raw"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveRootNativeFetch(t.Context(), "source", "review-packet", root, "root", attempt, args, "Source: https://example.invalid\n\nA source reports 42 units.", false, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	in := runInput{reviewOriginalIntentOwner: true, sessionID: "review-packet", execID: root, attemptID: &attempt, goal: "Find the fact. Cite the reported value"}
	in.initializeGoalControllers(a, make(chan domain.TimelineEvent, 20), []domain.IntentPlanStep{{ID: "source-step", Task: "Find source", AcceptanceCriteria: []string{"Cite the reported value"}}})
	if err := in.plan.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := in.evidenceReviewPacket(t.Context(), a); err == nil {
		t.Fatal("pending work accepted")
	}
	if err := in.plan.transition(t.Context(), "source-step", "running", "", "root"); err != nil {
		t.Fatal(err)
	}
	if err := in.plan.transition(t.Context(), "source-step", "completed", "", "root"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.evidenceReviewPacket(t.Context(), a); err == nil {
		t.Fatal("unattached requirement accepted")
	}
	if err := in.progress.assess(t.Context(), "source-step", "Cite the reported value", "evidence_attached", []string{"source"}); err != nil {
		t.Fatal(err)
	}
	packet, err := in.evidenceReviewPacket(t.Context(), a)
	if err != nil || len(packet.Criteria) != 1 || len(packet.Sources) != 1 || packet.Criteria[0].EvidenceRefs[0] != "source" {
		t.Fatalf("packet=%+v err=%v", packet, err)
	}
	changed := in
	changed.goal = "Find the fact"
	if _, err := changed.evidenceReviewPacket(t.Context(), a); err == nil {
		t.Fatal("model-authored criterion without user provenance accepted")
	}
	if err := in.progress.assess(t.Context(), "source-step", "Cite the reported value", "unavailable", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := in.evidenceReviewPacket(t.Context(), a); err == nil {
		t.Fatal("unavailable requirement accepted")
	}
}
