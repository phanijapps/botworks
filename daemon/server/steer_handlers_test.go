package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apigen "zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// steerEngine records Steer calls and returns a scripted depth/error.
type steerEngine struct {
	domain.AgentEngine // nil: only Steer is exercised
	got                struct {
		session, text string
	}
	depth int
	err   error
}

func (e *steerEngine) Steer(_ context.Context, sessionID, text string) (int, error) {
	e.got.session, e.got.text = sessionID, text
	return e.depth, e.err
}

func newSteerServer(t *testing.T, eng *steerEngine) *Server {
	t.Helper()
	s := &Server{engine: eng}
	return s
}

// TestSteerSessionHandler: the endpoint decodes a UserInput, forwards the
// session and text to the engine, and returns the queue depth. A blank
// body is a 400; an engine refusal (blank text) is a 400 with its message.
func TestSteerSessionHandler(t *testing.T) {
	eng := &steerEngine{depth: 2}
	srv := newSteerServer(t, eng)
	body := strings.NewReader(`{"text":"focus on the oil bonds claim only"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/sessions/sess-1/steer", body)
	req.SetPathValue("sessionId", "sess-1")
	rec := httptest.NewRecorder()
	srv.SteerSession(rec, req, "sess-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if eng.got.session != "sess-1" || eng.got.text != "focus on the oil bonds claim only" {
		t.Fatalf("engine got %q / %q", eng.got.session, eng.got.text)
	}
	var out apigen.SteerResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Queued != 2 {
		t.Fatalf("response %q → %v (queued=%d)", rec.Body.String(), err, out.Queued)
	}

	// Malformed body → 400, engine not called.
	eng2 := &steerEngine{}
	srv2 := newSteerServer(t, eng2)
	rec2 := httptest.NewRecorder()
	srv2.SteerSession(rec2, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{bad`)), "sess-1")
	if rec2.Code != http.StatusBadRequest || eng2.got.text != "" {
		t.Fatalf("malformed body: status %d, engine text %q", rec2.Code, eng2.got.text)
	}

	// No live run → 409 so the client sends a normal turn instead.
	eng3 := &steerEngine{err: domain.ErrNoLiveRun}
	srv3 := newSteerServer(t, eng3)
	rec3 := httptest.NewRecorder()
	srv3.SteerSession(rec3, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"text":"continue"}`)), "sess-1")
	if rec3.Code != http.StatusConflict {
		t.Fatalf("no live run must be 409, got %d", rec3.Code)
	}
	// Any other engine refusal → 400 carrying the reason.
	eng4 := &steerEngine{err: context.DeadlineExceeded}
	srv4 := newSteerServer(t, eng4)
	rec4 := httptest.NewRecorder()
	srv4.SteerSession(rec4, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"text":"x"}`)), "sess-1")
	if rec4.Code != http.StatusBadRequest {
		t.Fatalf("engine refusal must be 400, got %d", rec4.Code)
	}
}

type guardedSteerEngine struct {
	steerEngine
	attempt string
}

func (e *guardedSteerEngine) SteerRun(_ context.Context, sessionID, text, attemptID string) (int, error) {
	e.attempt = attemptID
	e.got.session, e.got.text = sessionID, text
	return e.depth, e.err
}

func TestGuardedSteerSession(t *testing.T) {
	eng := &guardedSteerEngine{}
	eng.depth = 1
	srv := &Server{engine: eng}
	w := httptest.NewRecorder()
	srv.SteerSession(w, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"text":"update","run_id":"run-first"}`)), "sess")
	if w.Code != 200 || eng.attempt != "run-first" || eng.got.text != "update" {
		t.Fatalf("guarded update: %d %q %s", w.Code, eng.attempt, w.Body.String())
	}
	legacy := &steerEngine{}
	w = httptest.NewRecorder()
	(&Server{engine: legacy}).SteerSession(w, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"text":"update","run_id":"run-first"}`)), "sess")
	if w.Code != 409 || legacy.got.text != "" {
		t.Fatalf("unguarded fallback: %d %q", w.Code, legacy.got.text)
	}
}
