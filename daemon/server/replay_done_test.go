package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// web-replay-parity D-W1: the control frame's wire shape — its own event
// name (what the web client's listener keys on), the three contract fields
// and nothing else, never a TimelineEvent `kind`.
func TestReplayDoneControlFrameWireShape(t *testing.T) {
	rec := httptest.NewRecorder()
	writeReplayDone(rec, "evt-7", 7)
	body := rec.Body.String()
	lines := strings.Split(strings.TrimSuffix(body, "\n\n"), "\n")
	if len(lines) != 2 || lines[0] != "event: replay_done" || !strings.HasPrefix(lines[1], "data: ") {
		t.Fatalf("control frame = %q (want `event: replay_done` + one data line)", body)
	}
	var got struct {
		Type        string `json:"type"`
		LastEventID string `json:"last_event_id"`
		Count       int    `json:"count"`
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimPrefix(lines[1], "data: ")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("the data does not decode as the contract's ReplayDone: %v (%s)", err, lines[1])
	}
	if got.Type != "replay_done" || got.LastEventID != "evt-7" || got.Count != 7 {
		t.Fatalf("control frame data = %+v", got)
	}
	if strings.Contains(body, `"kind"`) {
		t.Fatalf("the control frame must not carry a TimelineEvent kind: %q", body)
	}
}
