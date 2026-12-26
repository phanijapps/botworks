package server

// The Timeline Tree nests (40c): a frame's `parent_id` — a delegated
// child's frames under their `delegation_started` — reaches a client on
// the events stream, replayed or live, as the contract's TimelineEvent
// has always allowed; a root frame carries none.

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

func TestSSEFramesCarryTheParent(t *testing.T) {
	t.Parallel()
	db, err := zbotstore.Open(t.TempDir() + "/parent.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root, _ := db.EnsureSession("sess-p", "research")
	started, _ := json.Marshal(map[string]any{"text": "delegated to reviewer", "agent": "", "delegation": map[string]any{"child_agent": "reviewer", "execution_id": "exec-child-r", "task": "review"}})
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-start", SessionID: "sess-p", ExecutionID: root, Kind: "delegation_started", Payload: string(started)}); err != nil {
		t.Fatal(err)
	}
	nested, _ := json.Marshal(map[string]any{"text": "shell", "agent": "reviewer", "tool": map[string]any{"tool": "shell"}})
	if err := db.AppendEvent(zbotstore.Event{ID: "evt-child", SessionID: "sess-p", ExecutionID: "exec-child-r", ParentID: "evt-start", Kind: "tool_call", Payload: string(nested)}); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	srv := New(nil, nil, nil, nil, nil, bus, db, nil, nil, nil, nil, "test")
	daemon := httptest.NewServer(srv.Routes())
	defer daemon.Close()
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = bus.Publish(context.Background(), domain.TimelineEvent{ID: "evt-live-child", SessionID: "sess-p", ParentID: "evt-start", ExecutionID: "exec-child-r", Kind: domain.EventAgentStep, Agent: "reviewer", Timestamp: time.Now()})
		_ = bus.Publish(context.Background(), domain.TimelineEvent{ID: "evt-live-root", SessionID: "sess-p", ExecutionID: root, Kind: domain.EventAgentStep, Agent: "", Timestamp: time.Now()})
	}()
	var sb strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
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
	type frame struct {
		ID       string          `json:"id"`
		ParentID json.RawMessage `json:"parent_id"`
	}
	byID := map[string]frame{}
	for _, line := range strings.Split(sb.String(), "\n") {
		if !strings.HasPrefix(line, "data:") || strings.Contains(line, `"type":"replay_done"`) {
			continue
		}
		var f frame
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data:")), &f); err != nil {
			t.Fatalf("frame: %v (%s)", err, line)
		}
		byID[f.ID] = f
	}
	for _, id := range []string{"evt-start", "evt-child", "evt-live-child", "evt-live-root"} {
		f, ok := byID[id]
		if !ok {
			t.Fatalf("frame %s missing; have %v", id, byID)
		}
		want := ""
		if id == "evt-child" || id == "evt-live-child" {
			want = `"evt-start"`
		}
		if string(f.ParentID) != want {
			t.Fatalf("frame %s: parent_id = %s, want %s", id, f.ParentID, want)
		}
	}
}
