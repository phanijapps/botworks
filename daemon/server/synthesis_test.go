package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

type retryStub struct {
	calls    int
	events   chan domain.TimelineEvent
	err      error
	reuseErr error
}

func (f *retryStub) Start(_ context.Context, _, _, _ string) (string, <-chan domain.TimelineEvent, error) {
	f.calls++
	return "retry", f.events, f.err
}
func (*retryStub) Cancel(string) bool                                         { return false }
func (*retryStub) ActiveSessions() []string                                   { return nil }
func (f *retryStub) CanReuse(string, string, []store.SynthesisEvidence) error { return f.reuseErr }

func TestRetrySynthesisAdmission(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	stub := &retryStub{events: make(chan domain.TimelineEvent)}
	server := &Server{db: db, chat: svc, synthesis: stub}
	send := func(id, body string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8787/api/sessions/"+id+"/synthesis-retries", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		server.Routes().ServeHTTP(w, req)
		return w.Code
	}
	if code := send("missing", `{"source_attempt_id":"a"}`); code != 404 {
		t.Fatalf("missing: %d", code)
	}
	release, ok := svc.TrySessionLease("research")
	if !ok {
		t.Fatal("fixture lease")
	}
	if code := send("research", `{"source_attempt_id":"a"}`); code != 409 {
		t.Fatalf("busy: %d", code)
	}
	release()
	stub.err = store.ErrSynthesisUnavailable
	if code := send("research", `{"source_attempt_id":"old"}`); code != 409 {
		t.Fatalf("stale: %d", code)
	}
	stub.err = nil
	if code := send("research", `{"source_attempt_id":"a"}`); code != 201 {
		t.Fatalf("start: %d", code)
	}
	if code := send("research", `{"source_attempt_id":"a"}`); code != 409 {
		t.Fatalf("concurrent: %d", code)
	}
	close(stub.events)
}
