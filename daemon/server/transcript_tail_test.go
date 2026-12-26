package server

import (
	"net/http"
	"testing"
)

// web-replay-parity D-W3: the last page in ONE request, paging further
// back with the returned cursor, and the cursors' mutual exclusion.
func TestTranscriptTail(t *testing.T) {
	url, _ := newChatDaemon(t, nil, nil)
	// five exchanges → ten rows (user + assistant each)
	for i := 0; i < 5; i++ {
		code, body := mutate(t, "POST", url+"/api/chat/messages", map[string]any{"text": "hi", "model": "ollama/m"})
		if code != http.StatusOK {
			t.Fatalf("send %d: %d %v", i, code, body)
		}
	}
	code, page := getJSON(t, url+"/api/chat/messages?before_seq=0&limit=2")
	if code != http.StatusOK || page["truncated"] != true {
		t.Fatalf("last page: %d %v", code, page)
	}
	rows := page["messages"].([]any)
	if len(rows) != 2 {
		t.Fatalf("last page has %d rows", len(rows))
	}
	a, b := rows[0].(map[string]any), rows[1].(map[string]any)
	if a["seq"].(float64) != 9 || b["seq"].(float64) != 10 {
		t.Fatalf("last page seqs = %v, %v (want 9, 10 ascending)", a["seq"], b["seq"])
	}
	if page["next_cursor"].(float64) != 9 {
		t.Fatalf("next_cursor = %v (want the lowest returned seq, 9)", page["next_cursor"])
	}
	code, prev := getJSON(t, url+"/api/chat/messages?before_seq=9&limit=4")
	if code != http.StatusOK || prev["truncated"] != true || prev["next_cursor"].(float64) != 5 {
		t.Fatalf("previous page: %d %v", code, prev)
	}
	if got := prev["messages"].([]any); len(got) != 4 || got[0].(map[string]any)["seq"].(float64) != 5 {
		t.Fatalf("previous page rows: %v", prev["messages"])
	}
	// the first page back is not truncated
	code, first := getJSON(t, url+"/api/chat/messages?before_seq=5&limit=10")
	if code != http.StatusOK || first["truncated"] != false {
		t.Fatalf("first page back: %d %v", code, first)
	}
	// the cursors are mutually exclusive; bounds are typed 400s
	for _, q := range []string{"after_seq=1&before_seq=5", "before_seq=-1", "before_seq=9223372036854775807"} {
		code, body := getJSON(t, url+"/api/chat/messages?"+q)
		if code != http.StatusBadRequest || body["code"] != "invalid_request" {
			t.Errorf("%s: %d %v (want 400 invalid_request)", q, code, body["code"])
		}
	}
}
