package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/store"
)

func TestStreamRechecksSessionAfterDeleteWins(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "stream-delete.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	for _, id := range []string{"karta", "compatible"} {
		if err := seedActiveWardSession(db, id); err != nil {
			t.Fatal(err)
		}
		service := &streamRaceChat{Service: svc, before: func(id string) error { return db.DeleteWardSession(id) }}
		s := &Server{db: db, chat: service}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "http://localhost:8787/api/chat/send", strings.NewReader(`{"session_id":"`+id+`","text":"continue","model":"p/m"}`))
		r.Header.Set("Content-Type", "application/json")
		if id == "karta" {
			s.Routes().ServeHTTP(w, r)
		} else {
			s.openAiStream(w, r, id, "continue", "p", "m", "research:p/m")
		}
		if w.Code != http.StatusNotFound || strings.Contains(w.Header().Get("Content-Type"), "event-stream") || !strings.Contains(w.Body.String(), "not_found") {
			t.Fatalf("%s committed SSE for a deleted session: %d %s", id, w.Code, w.Body.String())
		}
	}
}

type streamRaceChat struct {
	*chat.Service
	before func(string) error
}

func (s *streamRaceChat) AdmitStream(ctx context.Context, id string) (context.Context, func(), error) {
	if err := s.before(id); err != nil {
		return ctx, nil, err
	}
	return s.Service.AdmitStream(ctx, id)
}
