package eino

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// A still-pending instruction at the review boundary — accepted but not yet
// delivered, so it has no transcript row and no outcome — declines the review
// before any inference: the reviewer is never invoked and no verdict lands.
// Proven steering (confirmed, unknown or undelivered with its receipts) is what
// every other review test already runs with.
func TestUnprovenSteeringDeclinesReviewWithoutInference(t *testing.T) {
	t.Parallel()
	a, in, events := reviewFixture(t)
	payload, err := json.Marshal(domain.TimelineEvent{ID: "pending-steer", SessionID: in.sessionID, ExecutionID: in.execID,
		Steering: &domain.SteeringEvent{SubmissionID: "pending-steer", Status: "queued", Text: "keep this constraint"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = a.st.AppendQueuedSteering(t.Context(), store.Event{ID: "pending-steer", SessionID: in.sessionID, ExecutionID: in.execID, Kind: "agent_step", Payload: string(payload)}, *in.attemptID); err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.SetEvidenceReviewer(func(ctx context.Context, req EvidenceReviewRequest, start func(string) error, commit func(EvidenceReviewResult, error) error) error {
		calls++
		text := `{"goal_covered":true,"no_conflicts":true,"criteria":[{"id":"c1","supported":true,"evidence_refs":["review-source"]}]}`
		return commit(EvidenceReviewResult{Model: "prov/other", Text: text, FinishReason: "stop", TokensIn: 40, TokensOut: 10}, nil)
	})
	result := goalSynthesisTool{in: in, adapter: a, events: events}.Exec(t.Context(), `{}`)
	if result.Err != nil || result.AfterApproval == nil {
		t.Fatalf("review unavailable: %+v", result)
	}
	if _, err := result.AfterApproval(); err == nil || !strings.Contains(err.Error(), "steering chronology unproven") {
		t.Fatalf("an unproven chronology must decline the review: %v", err)
	}
	if calls != 0 {
		t.Fatalf("the reviewer inferred %d time(s) on an unproven chronology", calls)
	}
	rows, err := a.st.Events("review-run", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if strings.Contains(row.Payload, "sufficient for synthesis") {
			t.Fatalf("a verdict landed on an unproven chronology: %s", row.Payload)
		}
	}
}
