package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestExecutionTelemetrySnapshotAndReplay(t *testing.T) {
	url, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("telemetry-snapshot", "research")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i, phase := range []string{"running", "model"} {
		payload, err := json.Marshal(domain.TimelineEvent{ExecutionTelemetry: &domain.ExecutionTelemetry{
			Phase: phase, ObservedAt: now, UsageStatus: "pending",
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AppendEvent(store.Event{ID: "telemetry-" + phase, SessionID: "telemetry-snapshot", ExecutionID: root,
			Kind: string(domain.EventExecutionTelemetry), Payload: string(payload), CreatedAt: now.Add(time.Duration(1-i) * time.Second).Format(time.RFC3339Nano)}); err != nil {
			t.Fatal(err)
		}
	}
	code, body := getJSON(t, url+"/api/sessions/telemetry-snapshot/state")
	if code != http.StatusOK {
		t.Fatalf("state: %d %v", code, body)
	}
	execs := body["executions"].([]any)
	telemetry := execs[0].(map[string]any)["telemetry"].(map[string]any)
	if telemetry["phase"] != "model" || telemetry["usage_status"] != "pending" {
		t.Fatalf("latest inserted phase should win even when wall time moves backwards: %v", telemetry)
	}
	s := New(nil, nil, nil, nil, nil, nil, db, nil, nil, nil, nil, "test")
	replay, err := s.dbSessionEvents("telemetry-snapshot", "", 20)
	if err != nil || len(replay) != 2 || replay[1].ExecutionTelemetry == nil || replay[1].ExecutionTelemetry.Phase != "model" {
		t.Fatalf("replay: %+v, %v", replay, err)
	}
	w := httptest.NewRecorder()
	writeSSE(w, replay[1])
	if !strings.Contains(w.Body.String(), `"execution_telemetry"`) || !strings.Contains(w.Body.String(), `"phase":"model"`) {
		t.Fatalf("missing telemetry in SSE: %s", w.Body.String())
	}
}

func TestEvidenceReviewReplaysStructuredTelemetry(t *testing.T) {
	_, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("evidence-review", "research")
	if err != nil {
		t.Fatal(err)
	}
	in, out, ms := int64(24), int64(6), int64(120)
	payload, err := json.Marshal(domain.TimelineEvent{Text: "Independent assessment sufficient (unverified)", EvidenceReview: &domain.EvidenceReview{Status: "sufficient", Model: "p/reviewer", UsageStatus: "available", TokensIn: &in, TokensOut: &out, DurationMS: &ms}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AppendEvent(store.Event{ID: "review-event", SessionID: "evidence-review", ExecutionID: root, Kind: string(domain.EventAgentStep), Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, nil, db, nil, nil, nil, nil, "test")
	replay, err := s.dbSessionEvents("evidence-review", "", 20)
	if err != nil || len(replay) != 1 || replay[0].EvidenceReview == nil || replay[0].EvidenceReview.Model != "p/reviewer" {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	w := httptest.NewRecorder()
	writeSSE(w, replay[0])
	if !strings.Contains(w.Body.String(), `"evidence_review"`) || !strings.Contains(w.Body.String(), `"tokens_in":24`) {
		t.Fatalf("frame=%s", w.Body.String())
	}
}

func TestSteeringEventReplayPreservesLongInstruction(t *testing.T) {
	_, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("steer-replay", "research")
	if err != nil {
		t.Fatal(err)
	}
	instruction := strings.Repeat("x", 20000)
	payload, err := json.Marshal(domain.TimelineEvent{Text: "User steering queued for the next model turn", Steering: &domain.SteeringEvent{SubmissionID: "steer-id", Status: "queued", Text: instruction}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AppendEvent(store.Event{ID: "steer-id", SessionID: "steer-replay", ExecutionID: root, Kind: string(domain.EventAgentStep), Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, nil, db, nil, nil, nil, nil, "test")
	replay, err := s.dbSessionEvents("steer-replay", "", 20)
	if err != nil || len(replay) != 1 || replay[0].Steering == nil || replay[0].Steering.SubmissionID != "steer-id" || replay[0].Steering.Text != instruction {
		t.Fatalf("steering replay failed: %v", err)
	}
	w := httptest.NewRecorder()
	writeSSE(w, replay[0])
	if !strings.Contains(w.Body.String(), `"submission_id":"steer-id"`) || !strings.Contains(w.Body.String(), instruction) {
		t.Fatal("steering SSE did not retain the full instruction")
	}
}
