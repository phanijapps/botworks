package server

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestOriginalResearchIntentStateIsOptionalAndIndependent(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	s := &Server{db: db}
	v, err := s.originalResearchIntent("research")
	if err != nil || v != nil {
		t.Fatalf("empty: %+v %v", v, err)
	}
	if _, err = db.ClaimResearchIntent("research", "Original purpose"); err != nil {
		t.Fatal(err)
	}
	v, err = s.originalResearchIntent("research")
	if err != nil || v == nil || v.Goal != "Original purpose" || v.AnalysisAvailability != "unavailable" {
		t.Fatalf("state: %+v %v", v, err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = json.Unmarshal(raw, &decoded); err != nil || decoded["goal"] != "Original purpose" {
		t.Fatalf("json: %s %v", raw, err)
	}
}

func TestSessionStateKeepsOriginalAcrossLaterBypass(t *testing.T) {
	t.Parallel()
	url, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("intent-state", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ClaimResearchIntent("intent-state", "original question"); err != nil {
		t.Fatal(err)
	}
	execID := insertLegacyAnalystRow(t, db, "intent-state", root, "original question")
	ev := domain.TimelineEvent{ID: "analysis-first", SessionID: "intent-state", ExecutionID: execID, Kind: domain.EventAnalysisCompleted, IntentAnalysis: &domain.IntentAnalysisPayload{Status: domain.IntentStatusAnalyzed, PrimaryIntent: "original-intent"}}
	payload, err := json.Marshal(map[string]any{"intent_analysis": ev.IntentAnalysis})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AppendEvent(store.Event{ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: string(payload)}); err != nil {
		t.Fatal(err)
	}
	if err = db.CaptureResearchAnalysis("intent-state", "original question", ev); err != nil {
		t.Fatal(err)
	}
	later, err := json.Marshal(map[string]any{"intent_analysis": domain.IntentAnalysisPayload{Status: domain.IntentStatusBypassed, Reason: "research continuation reuses original session purpose"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AppendEvent(store.Event{ID: "later", SessionID: "intent-state", ExecutionID: root, Kind: string(domain.EventAnalysisBypassed), Payload: string(later)}); err != nil {
		t.Fatal(err)
	}
	code, state := getJSON(t, url+"/api/sessions/intent-state/state")
	if code != 200 {
		t.Fatalf("state %d: %v", code, state)
	}
	// the goal and the availability of an analysis recorded before the
	// analyst left survive later runs; the payload itself is not on the
	// wire (38c), and the retired rows never surface as state
	original, ok := state["original_research_intent"].(map[string]any)
	if !ok || original["goal"] != "original question" || original["analysis_availability"] != "available" {
		t.Fatalf("original: %v", state)
	}
	for _, gone := range []string{"analysis", "analysis_event_id", "analysis_execution_id"} {
		if _, has := original[gone]; has {
			t.Fatalf("the original intent carries %q: %v", gone, original)
		}
	}
	if _, has := state["intent_analysis"]; has {
		t.Fatalf("a retired analysis reached the state: %v", state["intent_analysis"])
	}
}

func TestSessionStateOmitsUnprovenLegacyPurpose(t *testing.T) {
	t.Parallel()
	url, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("legacy-intent-state", "research")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []store.Message{
		{ID: "lost-original", SessionID: "legacy-intent-state", ExecutionID: root, Role: "user", Content: "original"},
		{ID: "surviving-followup", SessionID: "legacy-intent-state", ExecutionID: root, Role: "user", Content: "follow-up"},
	} {
		if _, err = db.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.DB().Exec(`DELETE FROM messages WHERE id='lost-original'`); err != nil {
		t.Fatal(err)
	}
	code, state := getJSON(t, url+"/api/sessions/legacy-intent-state/state")
	if code != 200 {
		t.Fatalf("state %d: %v", code, state)
	}
	if original, exists := state["original_research_intent"]; exists && original != nil {
		t.Fatalf("unproven original purpose exposed: %v", original)
	}
}
