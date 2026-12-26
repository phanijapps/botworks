package server

import (
	"net/http"
	"testing"

	"zbot/engine/einohand/lib/store"
)

func TestPartialExecutionAppearsInSessionViews(t *testing.T) {
	url, db := newChatDaemon(t, nil, nil)
	root, err := db.EnsureSession("partial-view", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append(store.Message{ID: "partial-goal", SessionID: "partial-view", ExecutionID: root, Role: "user", Content: "goal"}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishExecution(root, "partial", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/sessions/partial-view", "/api/sessions/partial-view/state"} {
		code, body := getJSON(t, url+path)
		if nested, ok := body["session"].(map[string]any); ok {
			body = nested
		}
		if code != http.StatusOK || body["status"] != "partial" {
			t.Fatalf("%s: %d %v", path, code, body)
		}
	}
	code, body := getJSON(t, url+"/api/sessions?limit=50")
	if code != http.StatusOK {
		t.Fatal(code)
	}
	var found bool
	for _, item := range body["sessions"].([]any) {
		session := item.(map[string]any)
		if session["id"] == "partial-view" {
			found = session["status"] == "partial"
		}
	}
	if !found {
		t.Fatalf("list did not report partial status: %v", body)
	}
}
