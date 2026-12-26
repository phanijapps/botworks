package server

import (
	"net/http"
	"testing"
)

// contract-parity: the warden marker is a FIELD on every session
// representation the unit harness can reach — list entries, detail, state
// (cancel needs an engine: the conformance suite covers it). No client
// infers it from the id any more.
func TestSessionWardenMarkerIsAField(t *testing.T) {
	url, db := newChatDaemon(t, nil, nil)
	wardenID, _, err := db.EnsureWardenSession("briefs")
	if err != nil {
		t.Fatal(err)
	}
	code, shell := mutate(t, "POST", url+"/api/sessions", map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("create status %d: %v", code, shell)
	}
	shellID := shell["id"].(string)

	// the list: every entry carries the field
	code, list := getJSON(t, url+"/api/sessions?limit=200")
	if code != http.StatusOK {
		t.Fatalf("list status %d: %v", code, list)
	}
	seen := map[string]bool{}
	for _, e := range list["sessions"].([]any) {
		m := e.(map[string]any)
		v, ok := m["is_warden"].(bool)
		if !ok {
			t.Fatalf("list entry %v carries no boolean is_warden", m["id"])
		}
		seen[m["id"].(string)] = v
	}
	if !seen[wardenID] || seen[shellID] {
		t.Fatalf("is_warden: warden %q = %v, shell %q = %v", wardenID, seen[wardenID], shellID, seen[shellID])
	}
	// detail + state + cancel
	for id, want := range map[string]bool{wardenID: true, shellID: false} {
		code, body := getJSON(t, url+"/api/sessions/"+id)
		if code != http.StatusOK || body["is_warden"] != want {
			t.Errorf("detail %s: status %d is_warden=%v (want %v)", id, code, body["is_warden"], want)
		}
		code, body = getJSON(t, url+"/api/sessions/"+id+"/state")
		if code != http.StatusOK {
			t.Errorf("state %s: status %d", id, code)
			continue
		}
		if sess, ok := body["session"].(map[string]any); !ok || sess["is_warden"] != want {
			t.Errorf("state %s: session.is_warden=%v (want %v)", id, sess["is_warden"], want)
		}
	}
}

// contract-parity: the events endpoint answers the typed 404 BEFORE any
// stream header — a stream is never opened for an unknown session.
func TestEventsUnknownSessionIsATyped404(t *testing.T) {
	url, _ := newChatDaemon(t, nil, nil)
	code, shell := mutate(t, "POST", url+"/api/sessions", map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("create status %d: %v", code, shell)
	}
	res, err := http.Get(url + "/api/sessions/no-such-session/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown session: status %d, want 404", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("unknown session: Content-Type %q, want the typed JSON error (no stream header)", ct)
	}
	// A KNOWN session still streams — proven where a real bus exists: the
	// conformance suite's `events.opens` against the real daemon (this
	// harness has no event bus, so the stream path panics here).
}

// contract-parity: a cursor the server cannot read as a bounded offset is
// a typed 400 — never a wrap-around panic.
func TestSessionsCursorBounds(t *testing.T) {
	url, _ := newChatDaemon(t, nil, nil)
	for _, cursor := range []string{"9223372036854775807", "-1", "abc", "4294967296"} {
		code, body := getJSON(t, url+"/api/sessions?cursor="+cursor)
		if code != http.StatusBadRequest || body["code"] != "invalid_request" {
			t.Errorf("cursor %q: status %d code %v, want 400 invalid_request", cursor, code, body["code"])
		}
	}
	if code, _ := getJSON(t, url+"/api/sessions?cursor=0&limit=1"); code != http.StatusOK {
		t.Errorf("cursor 0: status %d, want 200", code)
	}
}
