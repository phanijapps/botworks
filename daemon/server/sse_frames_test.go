package server

// Restored from the deleted intent_stream_test.go (38c, review round 1):
// the attribution coverage was not the analyst's and must not go with it.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// run-legibility: every SSE frame names its agent and execution — live
// frames from the bus event, replayed rows from the payload's agent or,
// for rows that predate it, from the execution they belong to; the
// delegation lifecycle payload rides its kinds.
func TestSSEFramesAttributed(t *testing.T) {
	t.Parallel()
	db, err := zbotstore.Open(t.TempDir() + "/attrib.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root, _ := db.EnsureSession("sess-a", "research")
	// A legacy row: no agent in the payload, attributed through the join.
	child, _ := db.CreateChildExecution("sess-a", root, "research-agent")
	legacy, _ := json.Marshal(map[string]any{"text": "child reads", "tool": "read"})
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-legacy", SessionID: "sess-a", ExecutionID: child, Kind: "tool_call", Payload: string(legacy)}); err != nil {
		t.Fatal(err)
	}
	// A current row: the payload's agent wins over the join.
	cur, _ := json.Marshal(map[string]any{"text": "t", "agent": "root"})
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-cur", SessionID: "sess-a", ExecutionID: root, Kind: "agent_step", Payload: string(cur)}); err != nil {
		t.Fatal(err)
	}
	// The analyst's row, as an older daemon persisted it: retired (38c) —
	// it stays in the database and never reaches the stream.
	analyst := insertLegacyAnalystRow(t, db, "sess-a", root, "analyze")
	an, _ := json.Marshal(map[string]any{"text": "Task Analysis: x", "agent": "intent-analyst", "intent_analysis": map[string]any{"status": "analyzed", "primary_intent": "x"}})
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-analysis", SessionID: "sess-a", ExecutionID: analyst, Kind: "analysis_completed", Payload: string(an)}); err != nil {
		t.Fatal(err)
	}
	// A delegation lifecycle row with its payload.
	dp, _ := json.Marshal(map[string]any{"text": "research-agent finished", "agent": "research-agent", "delegation": map[string]any{"child_agent": "research-agent", "task": "x", "execution_id": child, "tokens_in": 1102, "tokens_out": 7961, "duration_ms": 84000, "status": "completed"}})
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-done", SessionID: "sess-a", ExecutionID: child, Kind: "delegation_completed", Payload: string(dp)}); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	srv := New(nil, nil, nil, nil, nil, bus, db, nil, nil, nil, nil, "test")
	daemon := httptest.NewServer(srv.Routes())
	defer daemon.Close()
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = bus.Publish(context.Background(), domain.TimelineEvent{ID: "evt-live", SessionID: "sess-a", ExecutionID: root, Kind: domain.EventToolCall, Agent: "root", Text: "shell", Timestamp: time.Now(), ToolCall: &domain.ToolCallPayload{Tool: "shell"}})
		_ = bus.Publish(context.Background(), domain.TimelineEvent{ID: "evt-live-child", SessionID: "sess-a", ExecutionID: child, Kind: domain.EventDelegation, Agent: "research-agent", Text: "read", Timestamp: time.Now(), ToolCall: &domain.ToolCallPayload{Tool: "read"}})
	}()
	var sb strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, daemon.URL+"/api/sessions/sess-a/events", nil)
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
	// Decode every frame independently: each must name its agent and
	// execution; the lifecycle frame carries its payload.
	type frame struct {
		ID          string                    `json:"id"`
		Kind        string                    `json:"kind"`
		Agent       string                    `json:"agent"`
		ExecutionID string                    `json:"execution_id"`
		Timestamp   string                    `json:"timestamp"`
		Delegation  *domain.DelegationPayload `json:"delegation"`
	}
	byID := map[string]frame{}
	replayDone := 0
	for _, line := range strings.Split(sb.String(), "\n") {
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		if strings.Contains(line, `"type":"replay_done"`) {
			// the seam's control frame (web-replay-parity) — not a TimelineEvent
			replayDone++
			continue
		}
		var f frame
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data:")), &f); err != nil {
			t.Fatalf("frame: %v (%s)", err, line)
		}
		byID[f.ID] = f
	}
	if replayDone != 1 {
		t.Fatalf("exactly one replay_done control frame, got %d", replayDone)
	}
	want := map[string]frame{
		"evt-legacy":     {Kind: "tool_call", Agent: "research-agent", ExecutionID: child}, // legacy row via the join
		"evt-cur":        {Kind: "agent_step", Agent: "root", ExecutionID: root},           // payload agent
		"evt-done":       {Kind: "delegation_completed", Agent: "research-agent", ExecutionID: child},
		"evt-live":       {Kind: "tool_call", Agent: "root", ExecutionID: root},             // live root
		"evt-live-child": {Kind: "delegation", Agent: "research-agent", ExecutionID: child}, // live child
	}
	if _, has := byID["evt-analysis"]; has {
		t.Fatalf("a retired analysis row reached the stream: %+v", byID["evt-analysis"])
	}
	for id, w := range want {
		f, ok := byID[id]
		if !ok {
			t.Fatalf("frame %s missing; have %v", id, byID)
		}
		if f.Kind != w.Kind || f.Agent != w.Agent || f.ExecutionID != w.ExecutionID {
			t.Fatalf("frame %s: got %+v want %+v", id, f, w)
		}
	}
	if d := byID["evt-done"].Delegation; d == nil || d.TokensIn != 1102 || d.Status != "completed" || d.ChildAgent != "research-agent" {
		t.Fatalf("delegation payload: %+v", byID["evt-done"].Delegation)
	}
	// Every frame carries the contract-required timestamp (replay: the
	// row's created_at; live: the event's time).
	for id, f := range byID {
		if f.Timestamp == "" {
			t.Fatalf("frame %s lacks a timestamp", id)
		}
	}
}
