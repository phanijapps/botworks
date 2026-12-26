package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"zbot/daemon/chat"
	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

type submissionEngine struct {
	domain.AgentEngine
	db         *store.Store
	fail       atomic.Bool
	admissions atomic.Int32
}

func (e *submissionEngine) RunGoal(ctx context.Context, goal domain.GoalRequest) (<-chan domain.TimelineEvent, error) {
	if e.fail.Swap(false) {
		return nil, errors.New("fixture refused admission before starting")
	}
	if _, err := e.db.AdmitGoalRoot(ctx, goal.SessionID, "fixture-run", false); err != nil {
		return nil, err
	}
	e.admissions.Add(1)
	events := make(chan domain.TimelineEvent)
	close(events)
	return events, nil
}

func TestGoalSubmissionRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "receipts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.EnsureSessionShell("research", "research"); err != nil {
		t.Fatal(err)
	}
	engine := &submissionEngine{db: db}
	s := &Server{db: db, chat: chat.New(db, nil, nil, nil, nil, nil, nil), engine: engine}
	route := s.Routes()
	request := func(method, peer, payload string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1/api/sessions/research/goal-submissions/event-1", strings.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		route.ServeHTTP(w, r)
		return w
	}
	const local = "127.0.0.1:15432"
	const input = `{"goal":"prepare result","model":"fixture/m"}`
	if w := request(http.MethodPut, "192.0.2.1:15432", input); w.Code != http.StatusForbidden {
		t.Fatalf("remote peer: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, local, ""); w.Code != http.StatusNotFound {
		t.Fatalf("missing receipt: %d %s", w.Code, w.Body.String())
	}
	engine.fail.Store(true)
	if w := request(http.MethodPut, local, input); w.Code != http.StatusBadGateway {
		t.Fatalf("pre-admission failure: %d %s", w.Code, w.Body.String())
	}
	if w := request(http.MethodGet, local, ""); w.Code != http.StatusNotFound {
		t.Fatalf("rejected work has a receipt: %d %s", w.Code, w.Body.String())
	}
	var callers sync.WaitGroup
	for range 8 {
		callers.Go(func() {
			w := request(http.MethodPut, local, input)
			var receipt apigen.GoalSubmission
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt.RunId != "fixture-run" {
				t.Errorf("repeated submit: %d %s", w.Code, w.Body.String())
			}
		})
	}
	callers.Wait()
	if engine.admissions.Load() != 1 {
		t.Fatalf("started %d runs", engine.admissions.Load())
	}
	if w := request(http.MethodPut, local, `{"goal":"different"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "submission_conflict") {
		t.Fatalf("changed input: %d %s", w.Code, w.Body.String())
	}
}
