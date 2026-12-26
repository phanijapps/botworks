package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/daemon/scheduler"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestWardSessionDeleteRoute(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, id := range []string{"default", "outside", "target", "other"} {
		kind := "research"
		if id == "default" {
			kind = "chat"
		}
		exec, err := db.EnsureSession(id, kind)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Append(store.Message{ID: id + "-m", SessionID: id, ExecutionID: exec, Role: "user", Content: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"target", "other"} {
		if err := db.SetSessionWard(id, "india-analysis"); err != nil {
			t.Fatal(err)
		}
	}
	warden, _, err := db.EnsureWardenSession("india-analysis")
	if err != nil {
		t.Fatal(err)
	}
	var dropped string
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	engine := &heldGoalEngine{events: make(chan domain.TimelineEvent)}
	s := &Server{db: db, chat: svc, engine: engine, wardDropper: func(id string) { dropped = id }}
	route := s.Routes()
	request := func(method, path string, status int, match string) {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost:8787"+path, nil)
		rw := httptest.NewRecorder()
		route.ServeHTTP(rw, r)
		if rw.Code != status || !strings.Contains(rw.Body.String(), match) {
			t.Fatalf("%s %s: got %d %s, want %d body containing %q", method, path, rw.Code, rw.Body.String(), status, match)
		}
	}
	for _, id := range []string{"default", warden} {
		request(http.MethodDelete, "/api/sessions/"+id, http.StatusConflict, "session_protected")
	}
	startGoal := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://localhost:8787/api/goals", strings.NewReader(`{"session_id":"target","goal":"held test goal","model":"p/m"}`))
		r.Header.Set("Content-Type", "application/json")
		rw := httptest.NewRecorder()
		route.ServeHTTP(rw, r)
		return rw
	}
	if got := startGoal(); got.Code != http.StatusCreated {
		t.Fatalf("goal failed to acquire lease: %d %s", got.Code, got.Body.String())
	}
	defer func() {
		if engine.events != nil {
			close(engine.events)
		}
	}()
	if got := startGoal(); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "session_busy") || engine.calls != 1 {
		t.Fatalf("overlapping goal was not rejected: %d %s (%d calls)", got.Code, got.Body.String(), engine.calls)
	}
	request(http.MethodDelete, "/api/sessions/target", http.StatusConflict, "session_busy")
	request(http.MethodGet, "/api/sessions/target", http.StatusOK, "target")
	close(engine.events)
	engine.events = nil
	for deadline := time.Now().Add(time.Second); svc.SessionBusy("target"); {
		if time.Now().After(deadline) {
			t.Fatal("goal did not release lease after draining")
		}
		time.Sleep(time.Millisecond)
	}
	request(http.MethodDelete, "/api/sessions/target", http.StatusNoContent, "")
	if dropped != "target" {
		t.Fatalf("did not evict the deleted ward host, got %q", dropped)
	}
	request(http.MethodGet, "/api/sessions/target", http.StatusNotFound, "not_found")
	request(http.MethodGet, "/api/sessions/other", http.StatusOK, "other")
	listed := httptest.NewRecorder()
	route.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "http://localhost:8787/api/sessions", nil))
	if listed.Code != http.StatusOK || strings.Contains(listed.Body.String(), `"target"`) || !strings.Contains(listed.Body.String(), `"other"`) {
		t.Fatalf("roster shows wrong sessions after deletion: %d %s", listed.Code, listed.Body.String())
	}
	request(http.MethodDelete, "/api/sessions/target", http.StatusNotFound, "not_found")
	request(http.MethodDelete, "/api/chat/messages?session_id=default", http.StatusNoContent, "")
	request(http.MethodGet, "/api/sessions/default", http.StatusOK, "default")
	rows, err := db.Replay("default", 0, 20)
	if err != nil || len(rows) != 0 {
		t.Fatalf("quick chat did not clear: %d rows (%v)", len(rows), err)
	}
}

type heldGoalEngine struct {
	domain.AgentEngine
	events  chan domain.TimelineEvent
	calls   int
	onStart func(domain.GoalRequest) error
	live    map[string]bool // sessions with a live run (IsLive); nil = none
}

// IsLive: the engine's liveness truth for the roster reconcile. Defined
// on the fake (not left to the nil embedded interface) so the reconcile
// really runs in these tests instead of being swallowed as a panic.
func (e *heldGoalEngine) IsLive(sessionID string) bool {
	return e.live != nil && e.live[sessionID]
}

func (e *heldGoalEngine) RunGoal(_ context.Context, req domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	e.calls++
	if e.onStart != nil {
		if err := e.onStart(req); err != nil {
			return nil, err
		}
	}
	return e.events, nil
}

func TestScheduledWardBoundGoalHoldsSessionLease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "sched.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := os.WriteFile(filepath.Join(dir, "digest.yaml"), []byte("name: digest\nschedule: '0 7 * * *'\ngoal: digest\nmissed_policy: catch_up\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stateFile := filepath.Join(dir, "state.json")
	if err := os.WriteFile(stateFile, []byte(`{"digest":"2026-11-01T07:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Schedules: dir})
	started := make(chan error, 1)
	wait := make(chan domain.TimelineEvent)
	defer close(wait)
	engine := &heldGoalEngine{events: wait, onStart: func(req domain.GoalRequest) error {
		err := seedActiveWardSession(db, req.SessionID)
		started <- err
		return err
	}}
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	sched := scheduler.New(reg, engine, nil, nil, func() time.Time { return time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC) }, stateFile)
	sched.SetRunAdmission(svc.TrySessionLease)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go sched.Run(ctx)
	select {
	case err := <-started:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("catch-up run did not start")
	}
	s := &Server{db: db, chat: svc}
	assertActiveWardDeletionDenied(t, s, "sched-digest")
}

func TestUnnamedWardBoundGoalHoldsSessionLease(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "unnamed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var id string
	wait := make(chan domain.TimelineEvent)
	defer close(wait)
	engine := &heldGoalEngine{events: wait, onStart: func(req domain.GoalRequest) error {
		id = req.SessionID
		return seedActiveWardSession(db, id)
	}}
	s := &Server{db: db, chat: chat.New(db, nil, nil, nil, nil, nil, nil), engine: engine}
	route := s.Routes()
	r := httptest.NewRequest(http.MethodPost, "http://localhost:8787/api/goals", strings.NewReader(`{"goal":"unnamed","model":"p/m"}`))
	r.Header.Set("Content-Type", "application/json")
	created := httptest.NewRecorder()
	route.ServeHTTP(created, r)
	if created.Code != http.StatusCreated || !strings.HasPrefix(id, "goal-") || !strings.Contains(created.Body.String(), id) {
		t.Fatalf("unnamed goal did not expose its admitted session: %q %d %s", id, created.Code, created.Body.String())
	}
	assertActiveWardDeletionDenied(t, s, id)
}

func seedActiveWardSession(db *store.Store, id string) error {
	exec, err := db.EnsureSession(id, "research")
	if err != nil {
		return err
	}
	if err := db.SetSessionWard(id, "india-analysis"); err != nil {
		return err
	}
	_, err = db.Append(store.Message{ID: "in-progress", SessionID: id, ExecutionID: exec, Role: "user", Content: "do work"})
	return err
}

func assertActiveWardDeletionDenied(t *testing.T, s *Server, id string) {
	t.Helper()
	blocked := httptest.NewRecorder()
	s.Routes().ServeHTTP(blocked, httptest.NewRequest(http.MethodDelete, "http://localhost:8787/api/sessions/"+id, nil))
	rows, err := s.db.Replay(id, 0, 10)
	if blocked.Code != http.StatusConflict || !strings.Contains(blocked.Body.String(), "session_busy") || err != nil || len(rows) != 1 {
		t.Fatalf("active session %s was not protected: %d %d rows %v", id, blocked.Code, len(rows), err)
	}
}

// The unbound-shell leak (2026-12-01): a New Research shell that never
// entered a ward used to be refused by DELETE (session_protected) and so
// could never be removed. It is an ordinary session now. And a root row
// left 'running' with no live run (its client went away before the run
// reached the engine) is a ghost: the roster closes it on read, so the
// session stops showing as working and deletion's busy check is honest.
func TestUnboundShellDeletesAndRosterClosesGhostRuns(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// An abandoned shell: row opened 'running', no run ever reached the engine.
	ghost, err := db.EnsureSession("shell-ghost", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append(store.Message{ID: "shell-ghost-m", SessionID: "shell-ghost", ExecutionID: ghost, Role: "user", Content: "long question"}); err != nil {
		t.Fatal(err)
	}
	engine := &heldGoalEngine{events: make(chan domain.TimelineEvent)} // live == nil: nothing is live
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	s := &Server{db: db, chat: svc, engine: engine}
	route := s.Routes()
	// Age the row past the reconcile's grace window (a just-opened row is
	// a send in flight, not a ghost).
	if _, err := db.DB().Exec(`UPDATE executions SET created_at = strftime('%Y-%m-%dT%H:%M:%fZ','now','-60 seconds') WHERE id = ?`, ghost); err != nil {
		t.Fatal(err)
	}

	// 1. The roster reconciles the ghost before answering: not running.
	listed := httptest.NewRecorder()
	route.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "http://localhost:8787/api/sessions", nil))
	if listed.Code != http.StatusOK {
		t.Fatalf("list: %d %s", listed.Code, listed.Body.String())
	}
	if strings.Contains(listed.Body.String(), `"running"`) {
		t.Fatalf("ghost run still reported as running: %s", listed.Body.String())
	}
	if st, _, _ := db.ExecutionResult("exec-root-shell-ghost"); st != "interrupted" {
		t.Fatalf("ghost row not closed by the roster: %q", st)
	}

	// 2. DELETE the unbound shell: 204, gone with its execution history.
	rw := httptest.NewRecorder()
	route.ServeHTTP(rw, httptest.NewRequest(http.MethodDelete, "http://localhost:8787/api/sessions/shell-ghost", nil))
	if rw.Code != http.StatusNoContent {
		t.Fatalf("unbound shell should delete with 204, got %d %s", rw.Code, rw.Body.String())
	}
	if sess, _ := db.Session("shell-ghost"); sess != nil {
		t.Fatal("shell still present after delete")
	}
	var n int
	if err := db.DB().QueryRow(`SELECT count(*) FROM executions WHERE session_id = 'shell-ghost'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("execution rows survived: n=%d err=%v", n, err)
	}
}
