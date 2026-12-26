package server

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

type jobReader struct {
	domain.AgentEngine
	db *store.Store
}

func (e jobReader) ManagedJob(session, id string, _ bool) (domain.ManagedJob, error) {
	j, err := e.db.ReadJob(session, id)
	return j.ManagedJob, err
}

type stalledStream struct {
	*httptest.ResponseRecorder
	subscribed chan struct{}
	resume     chan struct{}
	cancel     context.CancelFunc
}

func (s *stalledStream) Flush() {
	s.ResponseRecorder.Flush()
	if s.subscribed != nil {
		close(s.subscribed)
		s.subscribed = nil
		<-s.resume
	}
	if strings.Contains(s.Body.String(), `"status":"succeeded"`) {
		s.cancel()
	}
}

func TestManagedJobSlowSubscriber(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "sse.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	exec, err := db.EnsureSession("owner", "research")
	if err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New(eventbus.WithBuffer(2))
	t.Cleanup(bus.Close)
	server := &Server{db: db, bus: bus, engine: jobReader{db: db}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	sub := make(chan struct{})
	resume := make(chan struct{})
	w := &stalledStream{ResponseRecorder: httptest.NewRecorder(), subscribed: sub, resume: resume, cancel: cancel}
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.StreamSessionEvents(w, httptest.NewRequest("GET", "/api/sessions/owner/events", nil).WithContext(ctx), "owner")
	}()
	select {
	case <-sub:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	j, ok, err := db.AdmitJob(store.JobReceipt{ManagedJob: domain.ManagedJob{ID: "job", ExecutionID: exec}, SessionID: "owner", AttemptID: "attempt", CallID: "call", Fingerprint: "fixture"})
	if err != nil || !ok {
		t.Fatal(err)
	}
	for i := range 5 {
		j, err = db.AdvanceJob(j, domain.JobRunning, int64(i)*1000, int64(i))
		if err != nil {
			t.Fatal(err)
		}
		if err := bus.Publish(ctx, j.JobEvent()); err != nil {
			t.Fatal(err)
		}
	}
	j, err = db.AdvanceJob(j, domain.JobSucceeded, 6000, 500)
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(ctx, j.JobEvent()); err != nil {
		t.Fatal(err)
	}
	// A subsequent ordinary notification can evict the terminal frame.
	for range 2 {
		if err := bus.Publish(ctx, domain.TimelineEvent{Kind: domain.EventAgentStep, SessionID: "owner"}); err != nil {
			t.Fatal(err)
		}
	}
	close(resume)
	<-done
	if strings.Count(w.Body.String(), "event: managed_job") != int(j.Sequence) || strings.Count(w.Body.String(), `"status":"succeeded"`) != 1 {
		t.Fatal(w.Body.String())
	}
	replay, err := server.dbSessionEvents("owner", "", 100)
	if err != nil || len(replay) != int(j.Sequence) || *replay[len(replay)-1].ManagedJob != j.ManagedJob {
		t.Fatal(err)
	}
}
