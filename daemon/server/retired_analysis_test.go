package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// retiredAnalysisFixture is a session holding the analyst's rows as an
// older daemon wrote them: a completed analysis with its payload, a
// bypassed one, and a pre-upgrade `intent_analysis` row — plus one
// ordinary session row, so the stream itself is proven to work.
func retiredAnalysisFixture(t *testing.T) (*zbotstore.Store, *httptest.Server) {
	t.Helper()
	db, err := zbotstore.Open(t.TempDir() + "/retired.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	analysis := &domain.IntentAnalysisPayload{
		Status: domain.IntentStatusAnalyzed, PrimaryIntent: "do-research",
		Complexity: domain.ComplexityL, Approach: domain.ApproachGraph, WardName: "stock-analysis",
		Model: "zai/glm-5.3-flash", TokensIn: 1200, TokensOut: 180,
	}
	payload, _ := json.Marshal(map[string]any{"text": "Task Analysis: do-research", "intent_analysis": analysis})
	if _, err := db.EnsureSession("sess-r", "research"); err != nil {
		t.Fatal(err)
	}
	for _, e := range []zbotstore.Event{
		{ID: "evt-s", SessionID: "sess-r", Kind: string(domain.EventSession), Payload: `{"text":"goal: do research"}`},
		{ID: "evt-c", SessionID: "sess-r", Kind: string(domain.EventAnalysisCompleted), Payload: string(payload)},
		{ID: "evt-b", SessionID: "sess-r", Kind: string(domain.EventAnalysisBypassed), Payload: `{"intent_analysis":{"status":"bypassed","reason":"off"}}`},
		{ID: "evt-l", SessionID: "sess-r", Kind: "intent_analysis", Payload: `{"intent_analysis":{"status":"completed","primary_intent":"legacy"}}`},
	} {
		if err := db.AppendEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	srv := New(nil, nil, nil, nil, nil, eventbus.New(), db, nil, nil, nil, nil, "test")
	daemon := httptest.NewServer(srv.Routes())
	t.Cleanup(daemon.Close)
	return db, daemon
}

// TestRetiredAnalysisRowsDoNotReplay (38c): the analyst's rows — the four
// `analysis_*` kinds and the legacy `intent_analysis` one — stay in the
// database and never reach a client: a stream's replay carries the
// session's other rows only (the base replayed them with their payloads).
func TestRetiredAnalysisRowsDoNotReplay(t *testing.T) {
	t.Parallel()
	_, daemon := retiredAnalysisFixture(t)
	var sb strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, daemon.URL+"/api/sessions/sess-r/events", nil)
	res, err := daemon.Client().Do(req)
	if err == nil {
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			sb.WriteString(sc.Text() + "\n")
		}
	} else if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("GET events: %v", err)
	}
	body := sb.String()
	if !strings.Contains(body, "event: session") || !strings.Contains(body, "goal: do research") {
		t.Fatalf("the stream does not replay the session's rows:\n%s", body)
	}
	// the boundary frame names the last frame DELIVERED and counts the
	// frames — never a skipped row's id (review round 2)
	if done := readReplayDone(t, body); done["last_event_id"] != "evt-s" || done["count"] != float64(1) {
		t.Fatalf("replay_done = %v", done)
	}
	for _, gone := range []string{"event: analysis_", "intent_analysis", "do-research", "legacy"} {
		if strings.Contains(body, gone) {
			t.Fatalf("a retired analysis row reached the client (%q):\n%s", gone, body)
		}
	}
}

// TestSessionStateCarriesNoAnalysis (38c): the state surface has no
// `intent_analysis` block and no `intent_analysis_event`, and a research
// session's original intent is its goal with the analysis availability
// — the recorded payload is not on the wire.
func TestSessionStateCarriesNoAnalysis(t *testing.T) {
	t.Parallel()
	db, daemon := retiredAnalysisFixture(t)
	read := func(session string) map[string]any {
		res, err := http.Get(daemon.URL + "/api/sessions/" + session + "/state")
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("state %s: %v %v", session, err, res.StatusCode)
		}
		defer res.Body.Close()
		var state map[string]any
		if err := json.NewDecoder(res.Body).Decode(&state); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(state)
		for _, gone := range []string{"intent_analysis", "do-research", "legacy", "stock-analysis"} {
			if strings.Contains(string(raw), gone) {
				t.Fatalf("the state of %s carries a recorded analysis (%q): %s", session, gone, raw)
			}
		}
		return state
	}
	// the session with the analyst's rows: nothing of them on the wire
	read("sess-r")
	// a fresh research session: the original intent is the goal and its
	// availability — no analysis block to carry
	if _, err := db.EnsureSession("sess-clean", "research"); err != nil {
		t.Fatal(err)
	}
	if claimed, err := db.ClaimResearchIntent("sess-clean", "do research"); err != nil || !claimed {
		t.Fatalf("claim the research purpose: claimed=%v %v", claimed, err)
	}
	state := read("sess-clean")
	original, _ := state["original_research_intent"].(map[string]any)
	if original == nil || original["goal"] != "do research" || original["analysis_availability"] != "unavailable" {
		t.Fatalf("the original research intent: %v", state["original_research_intent"])
	}
	if len(original) != 2 {
		t.Fatalf("the original intent carries more than the goal and its availability: %v", original)
	}
}

// TestReplayPagesPastRetiredRows (38c, review round 1): a page of the
// replay that is all retired rows must not end the replay — the rows
// after it still reach the client (the cursor is the last row READ,
// delivered or not, and the loop continues while the store has more).
func TestReplayPagesPastRetiredRows(t *testing.T) {
	t.Parallel()
	db, err := zbotstore.Open(t.TempDir() + "/pages.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureSession("sess-p", "research"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 150; i++ {
		if err := db.AppendEvent(zbotstore.Event{ID: fmt.Sprintf("evt-a%03d", i), SessionID: "sess-p", Kind: string(domain.EventAnalysisBypassed), Payload: `{"intent_analysis":{"status":"bypassed"}}`}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-last", SessionID: "sess-p", Kind: string(domain.EventSession), Payload: `{"text":"goal: after the analyst"}`}); err != nil {
		t.Fatal(err)
	}
	srv := New(nil, nil, nil, nil, nil, eventbus.New(), db, nil, nil, nil, nil, "test")
	daemon := httptest.NewServer(srv.Routes())
	defer daemon.Close()
	var sb strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, daemon.URL+"/api/sessions/sess-p/events", nil)
	res, err := daemon.Client().Do(req)
	if err == nil {
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			sb.WriteString(sc.Text() + "\n")
		}
	} else if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("GET events: %v", err)
	}
	body := sb.String()
	if !strings.Contains(body, "after the analyst") {
		t.Fatalf("the row after a page of retired rows never reached the client:\n%s", body)
	}
	if done := readReplayDone(t, body); done["last_event_id"] != "evt-last" || done["count"] != float64(1) {
		t.Fatalf("replay_done = %v", done)
	}
	if strings.Contains(body, "event: analysis_") {
		t.Fatalf("a retired row reached the client:\n%s", body)
	}
}

// replayDone reads the stream's replay_done control frame.
func readReplayDone(t *testing.T, body string) map[string]any {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "data:") && strings.Contains(line, `"type":"replay_done"`) {
			var done map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data:")), &done); err != nil {
				t.Fatalf("replay_done frame: %v (%s)", err, line)
			}
			return done
		}
	}
	t.Fatalf("no replay_done frame in the stream:\n%s", body)
	return nil
}

// TestReplayDoneOnAnExactPage (38c, review round 2): a session holding
// exactly a page of rows ends its replay with the last delivered id —
// the empty tail page keeps the cursor it was given.
func TestReplayDoneOnAnExactPage(t *testing.T) {
	t.Parallel()
	db, err := zbotstore.Open(t.TempDir() + "/exact.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureSession("sess-x", "research"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if err := db.AppendEvent(zbotstore.Event{ID: fmt.Sprintf("evt-x%03d", i), SessionID: "sess-x", Kind: string(domain.EventAgentStep), Payload: `{"text":"step"}`}); err != nil {
			t.Fatal(err)
		}
	}
	srv := New(nil, nil, nil, nil, nil, eventbus.New(), db, nil, nil, nil, nil, "test")
	daemon := httptest.NewServer(srv.Routes())
	defer daemon.Close()
	var sb strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, daemon.URL+"/api/sessions/sess-x/events", nil)
	res, err := daemon.Client().Do(req)
	if err == nil {
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			sb.WriteString(sc.Text() + "\n")
		}
	} else if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("GET events: %v", err)
	}
	if done := readReplayDone(t, sb.String()); done["last_event_id"] != "evt-x099" || done["count"] != float64(100) {
		t.Fatalf("replay_done = %v", done)
	}
}
