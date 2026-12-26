package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func TestSSELiveAndReplayPayloads(t *testing.T) {
	t.Parallel()
	db, err := zbotstore.Open(filepath.Join(t.TempDir(), "sse.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root, err := db.EnsureSession("sess-payloads", "research")
	if err != nil {
		t.Fatal(err)
	}
	// Seed canonical tool_call, legacy flat chat tool_call, hook_decision, compaction_triggered, and alaya_tool_invoked.
	rows := []zbotstore.Event{
		{ID: "e-tc", SessionID: "sess-payloads", ExecutionID: root, Kind: string(domain.EventToolCall), Payload: `{"text":"shell","agent":"root","tool_call":{"tool":"shell","output":"ok"}}`},
		{ID: "e-legacy", SessionID: "sess-payloads", ExecutionID: root, Kind: string(domain.EventToolCall), Payload: `{"tool":"memory_recall","output":"hit","error":""}`},
		{ID: "e-hook", SessionID: "sess-payloads", ExecutionID: root, Kind: string(domain.EventHookDecision), Payload: `{"text":"hook allow","agent":"root","hook":{"action":"allow","reason":"ok"}}`},
		{ID: "e-comp", SessionID: "sess-payloads", ExecutionID: root, Kind: string(domain.EventCompactionTriggered), Payload: `{"text":"cleared","agent":"root","compaction":{"strategy":"clear","tokens_before":1000,"tokens_after":400}}`},
		{ID: "e-alaya", SessionID: "sess-payloads", ExecutionID: root, Kind: string(domain.EventAlayaToolInvoked), Payload: `{"text":"alaya","agent":"root","alaya_tool_invoked":{"tool":"memory_recall","outcome":"success","affected_ids":["r1"]}}`},
	}
	for _, ev := range rows {
		if err := db.AppendEvent(ev); err != nil {
			t.Fatal(err)
		}
	}

	bus := eventbus.New()
	srv := New(nil, nil, nil, nil, nil, bus, db, nil, nil, nil, nil, "test")

	// Verify replay encoding via writeSSE over dbSessionEvents.
	replayed, err := srv.dbSessionEvents("sess-payloads", "", 20)
	if err != nil || len(replayed) != len(rows) {
		t.Fatalf("replay count=%d err=%v", len(replayed), err)
	}
	rec := httptest.NewRecorder()
	for _, ev := range replayed {
		writeSSE(rec, ev)
	}
	wire := rec.Body.String()
	for _, want := range []string{`"tool_call":{"tool":"shell","output":"ok"}`, `"tool_call":{"tool":"memory_recall","output":"hit"}`, `"hook":{"action":"allow"`, `"compaction":{"strategy":"clear"`, `"alaya_tool_invoked":{"tool":"memory_recall"`} {
		if !strings.Contains(wire, want) {
			t.Fatalf("SSE replay missing %s in:\n%s", want, wire)
		}
	}
	if replayed[1].Text != "memory_recall" {
		t.Fatalf("legacy flat tool row should backfill Text, got %q", replayed[1].Text)
	}

	// Verify live event serialization on writeSSE.
	liveRec := httptest.NewRecorder()
	writeSSE(liveRec, sseEvent{
		ID: "live-1", SessionID: "sess-payloads", Kind: string(domain.EventToolCall), Text: "shell",
		ToolCall: &domain.ToolCallPayload{Tool: "shell", Output: "live-ok"}, Timestamp: time.Now().UTC(),
	})
	var frame map[string]any
	line := strings.TrimPrefix(strings.Split(strings.TrimSpace(liveRec.Body.String()), "\n")[1], "data: ")
	if err := json.Unmarshal([]byte(line), &frame); err != nil {
		t.Fatalf("live SSE JSON: %v", err)
	}
	if frame["tool_call"] == nil || frame["text"] != "shell" {
		t.Fatalf("live SSE missing tool_call/text: %+v", frame)
	}
	_ = http.StatusOK
}
