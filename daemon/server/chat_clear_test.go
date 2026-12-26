package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/store"
)

func TestClearChatExcludesRunsAndRevokesSources(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "clear.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	s := &Server{db: db, chat: svc}
	release, ok := svc.TrySessionLease("research")
	if !ok {
		t.Fatal("fixture lease")
	}
	run := func() int {
		w := httptest.NewRecorder()
		s.Routes().ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "http://localhost:8787/api/chat/messages?session_id=research", nil))
		return w.Code
	}
	if got := run(); got != http.StatusConflict {
		t.Fatalf("busy clear=%d", got)
	}
	release()
	if got := run(); got != http.StatusNoContent {
		t.Fatalf("clear=%d", got)
	}
}

func TestClearNonDefaultLeanSessionExcludesActiveExchange(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "clear-lean.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureSession("external-chat", "chat"); err != nil {
		t.Fatal(err)
	}
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	release, ok := svc.TryLeanClear()
	if !ok {
		t.Fatal("fixture lock")
	}
	s := &Server{db: db, chat: svc}
	w := httptest.NewRecorder()
	s.Routes().ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "http://localhost:8787/api/chat/messages?session_id=external-chat", nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("clear during lean exchange: %d", w.Code)
	}
	release(false)
}
