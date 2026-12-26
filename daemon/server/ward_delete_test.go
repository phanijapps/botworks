package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/wardtest"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/store"
)

func TestDeleteWardRoute(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "vault")
	vault, err := wardtest.New(root) // creates the root + archetype templates (the product's Bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, _, err := db.EnsureWardenSession("alpha"); err != nil {
		t.Fatal(err)
	}
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	evicted := ""
	s := &Server{db: db, chat: svc, wards: vault, wardEvictor: func(name string) { evicted = name }}
	route := s.Routes()
	del := func(path string) int {
		r := httptest.NewRequest(http.MethodDelete, "http://localhost:8787"+path, nil)
		w := httptest.NewRecorder()
		route.ServeHTTP(w, r)
		return w.Code
	}
	release, ok := svc.TrySessionLease("running")
	if !ok {
		t.Fatal("failed to acquire test lease")
	}
	if got := del("/api/wards/alpha"); got != http.StatusConflict {
		t.Fatalf("busy: %d", got)
	}
	if _, err := os.Stat(filepath.Join(root, "alpha")); err != nil {
		t.Fatal(err)
	}
	release()
	exclusive, ok := svc.TryVaultDeletion()
	if !ok {
		t.Fatal("failed to acquire deletion gate")
	}
	ensure := httptest.NewRequest(http.MethodPost, "http://localhost:8787/api/wards/alpha/warden", strings.NewReader("{}"))
	ensure.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	route.ServeHTTP(w, ensure)
	if w.Code != http.StatusConflict {
		t.Fatalf("warden creation during deletion: %d", w.Code)
	}
	exclusive()
	if got := del("/api/wards/alpha"); got != http.StatusNoContent {
		t.Fatalf("delete: %d", got)
	}
	if evicted != "alpha" {
		t.Fatalf("host not evicted: %s", evicted)
	}
	if sess, err := db.Session("ward-alpha"); err != nil || sess != nil {
		t.Fatalf("warden remains: %v %v", sess, err)
	}
	if got := del("/api/wards/alpha"); got != http.StatusNotFound {
		t.Fatalf("repeat: %d", got)
	}
}
