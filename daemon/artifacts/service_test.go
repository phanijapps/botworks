package artifacts

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestPublicationAndPolicy(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	source := domain.ArtifactSource{SessionID: "session", ExecutionID: "run", Agent: "root", Title: "Report", Filename: "report.txt"}
	prepare := func(text string) domain.ArtifactPublication {
		p, err := s.Prepare(ctx, source, strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	pending := prepare("cancelled")
	cfg := s.Settings()
	cfg.Enabled = false
	if _, err = s.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Enabled = true
	if _, err = s.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err = pending.Commit(ctx); !errors.Is(err, ErrDisabled) {
		t.Fatalf("stale commit: %v", err)
	}
	first, err := prepare("first").Commit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source.ArtifactID = first.ID
	source.ExpectedRevision = first.Revision
	second, err := prepare("second").Commit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.Revision == first.Revision {
		t.Fatal("revision identity invalid")
	}
	if _, err = prepare("stale update").Commit(ctx); err == nil {
		t.Fatal("stale revision committed")
	}
	s, err = New(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ id, text string }{{first.Revision, "first"}, {second.Revision, "second"}} {
		f, _, err := s.Open(first.ID, item.id, false)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || string(b) != item.text {
			t.Fatalf("content %q %v", b, err)
		}
	}
	if _, err = s.SetPublication(first.ID, first.Revision, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Open(first.ID, first.Revision, false); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if _, err = s.SetPublication(first.ID, first.Revision, true); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(first.ID); err != nil {
		t.Fatal(err)
	}
	list, err := s.List("")
	if err != nil || len(list) != 0 {
		t.Fatalf("catalog %v %v", list, err)
	}
}
