package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/store"
)

func TestSessionDraftHTTP(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/draft.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	srv := &Server{db: db}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if method == http.MethodPut {
			srv.PutSessionDraft(rec, req, "default")
		} else {
			srv.GetSessionDraft(rec, req, "default")
		}
		return rec
	}
	path := "/api/sessions/default/draft"
	if rec := call(http.MethodPut, path, `{"text":"unsent","revision":0}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	rec := call(http.MethodGet, path, "")
	var saved apigen.SessionDraft
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || saved.Text != "unsent" || saved.Revision != 1 {
		t.Fatalf("GET: %s, %v", rec.Body, err)
	}
	if rec := call(http.MethodPut, path, `{"text":"stale","revision":0}`); rec.Code != http.StatusConflict {
		t.Fatalf("conflict: %d %s", rec.Code, rec.Body)
	}
}
