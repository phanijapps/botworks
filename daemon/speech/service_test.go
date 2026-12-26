package speech

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type testAdapter struct {
	entered chan Profile
	release chan struct{}
}

func (a testAdapter) Generate(ctx context.Context, p Profile, _ Selection, chunks []string, emit func([]byte) error) error {
	a.entered <- p
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.release:
	}
	for range chunks {
		if err := emit(make([]byte, 48)); err != nil {
			return err
		}
	}
	return nil
}
func awaitState(t *testing.T, s *Service, id, token, state string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		v, e := s.Job(id, token)
		if e == nil && v.State == state {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job did not reach %s", state)
}
func TestProfileSwitchPinsActiveJob(t *testing.T) {
	s := New(t.Context(), t.TempDir())
	defer s.Close()
	ready := make(chan struct{})
	close(ready)
	preview := testAdapter{entered: make(chan Profile, 2), release: ready}
	s.adapters["local-http"] = preview
	for _, id := range []string{"first", "second"} {
		if err := s.Register(t.Context(), Profile{ID: id, Name: id, Engine: "local-http", Model: id, Version: "1", Endpoint: "http://127.0.0.1:8888/v1/audio/speech", Voices: []Voice{{ID: "voice", Name: "Voice"}}}); err != nil {
			t.Fatal(err)
		}
		sel := Selection{ProfileID: id, VoiceID: "voice", Speed: 1}
		if err := s.Select(t.Context(), sel); err == nil {
			t.Fatal("unvalidated profile activated")
		}
		job, err := s.Start("Sample.", &sel)
		if err != nil {
			t.Fatal(err)
		}
		<-preview.entered
		awaitState(t, s, job.ID, job.Token, "completed")
		_ = s.Cancel(job.ID, job.Token)
	}
	if err := s.Select(t.Context(), Selection{ProfileID: "first", VoiceID: "voice", Speed: 1}); err != nil {
		t.Fatal(err)
	}
	adapter := testAdapter{entered: make(chan Profile, 2), release: make(chan struct{})}
	s.adapters["local-http"] = adapter
	job, err := s.StartMessage("Hello there.", nil, "session", "message")
	if err != nil {
		t.Fatal(err)
	}
	if p := <-adapter.entered; p.ID != "first" {
		t.Fatalf("first profile: %s", p.ID)
	}
	if err := s.Select(t.Context(), Selection{ProfileID: "second", VoiceID: "voice", Speed: 1}); err != nil {
		t.Fatal(err)
	}
	next, err := s.StartMessage("Next response.", nil, "another", "another")
	if err != nil {
		t.Fatal(err)
	}
	if p := <-adapter.entered; p.ID != "second" {
		t.Fatalf("second profile: %s", p.ID)
	}
	if _, err := s.Job(job.ID, "incorrect"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unbound token received access")
	}
	if src, msg, err := s.Source(job.ID, job.Token); err != nil || src != "session" || msg != "message" {
		t.Fatal("source not pinned")
	}
	close(adapter.release)
	awaitState(t, s, job.ID, job.Token, "completed")
	awaitState(t, s, next.ID, next.Token, "completed")
	if err := s.Cancel(job.ID, job.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Segment(job.ID, job.Token, 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("cancelled job retained audio")
	}
}

func TestSpeechSafety(t *testing.T) {
	for _, endpoint := range []string{"https://127.0.0.1:1234", "http://example.com:80/speech", "http://localhost:1234", "http://127.0.0.1:1234/path?secret=x"} {
		if localEndpoint(endpoint) {
			t.Fatalf("allowed %s", endpoint)
		}
	}
	if !localEndpoint("http://127.0.0.1:8880/v1/audio/speech") {
		t.Fatal("loopback rejected")
	}
	spoken := strings.Join(segments("# Heading\n[Visible link](https://example.com)\n```bash\nsecret command\n```"), " ")
	if !strings.Contains(spoken, "Heading Visible link") || strings.Contains(spoken, "secret command") || strings.Contains(spoken, "https://") {
		t.Fatalf("unexpected projection: %q", spoken)
	}
}
