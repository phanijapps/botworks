package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/store"
)

func TestSessionStateRunBusy(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "run.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	const id = "settling"
	if _, err := db.EnsureSession(id, "research"); err != nil {
		t.Fatal(err)
	}
	engine := &heldGoalEngine{live: map[string]bool{id: true}}
	svc := chat.New(db, nil, nil, nil, nil, nil, nil)
	routes := (&Server{db: db, engine: engine, chat: svc}).Routes()
	assertBusy := func(want bool) {
		t.Helper()
		rw := httptest.NewRecorder()
		routes.ServeHTTP(rw, httptest.NewRequest(http.MethodGet, "http://localhost:8787/api/sessions/"+id+"/state", nil))
		var body map[string]any
		if err := json.Unmarshal(rw.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		code := rw.Code
		if code != http.StatusOK || body["run_busy"] != want || body["cancellable_run_id"] != nil {
			t.Fatalf("run busy = %v: %d %v", want, code, body)
		}
	}
	assertBusy(true)
	engine.live = nil
	assertBusy(false)
	_, release, err := svc.AdmitStream(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	assertBusy(true)
	release()
	assertBusy(false)
}
