package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zbot/engine/einohand/lib/wardtest"

	"zbot/daemon/server/apigen"
	zbotstore "zbot/engine/einohand/lib/store"
)

func TestAgentSessionOwnershipAfterReopen(t *testing.T) {
	first, home, _ := newAgentTestServer(t)
	dbPath := filepath.Join(home, "sessions.db")
	open := func() *zbotstore.Store {
		t.Helper()
		db, err := zbotstore.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	do := func(handler http.Handler, method, path, body string, status int) []byte {
		t.Helper()
		res := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://localhost:8787"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}
	first.db = open()
	root := filepath.Join(home, "wards")
	if err := os.MkdirAll(filepath.Join(root, "release"), 0o755); err != nil {
		t.Fatal(err)
	}
	vault, err := wardtest.New(root)
	if err != nil {
		t.Fatal(err)
	}
	first.wards = vault
	routes := first.Routes()
	do(routes, http.MethodPost, "/api/agents", `{"name":"reviewer"}`, http.StatusCreated)
	do(routes, http.MethodPost, "/api/sessions", `{"agent":"missing"}`, http.StatusNotFound)
	do(routes, http.MethodPost, "/api/sessions", `{"agent":"reviewer"}`, http.StatusBadRequest)
	do(routes, http.MethodPost, "/api/sessions", `{"ward":"release"}`, http.StatusBadRequest)
	do(routes, http.MethodPost, "/api/agents", `{"name":"owner","type":"ward","ward":"missing"}`, http.StatusBadRequest)
	do(routes, http.MethodPost, "/api/agents", `{"name":"owner","type":"ward","ward":"release","ward_default":true}`, http.StatusCreated)
	do(routes, http.MethodPatch, "/api/agents/owner", `{"ward":"release","display_name":"Release Lead"}`, http.StatusOK)
	do(routes, http.MethodPost, "/api/agents", `{"name":"second-owner","type":"ward","ward":"release","ward_default":true}`, http.StatusBadRequest)
	do(routes, http.MethodPost, "/api/sessions", `{"agent":"owner","ward":"other"}`, http.StatusBadRequest)
	body := do(routes, http.MethodPost, "/api/sessions", `{"ward":"release","title":"Release review"}`, http.StatusCreated)
	var created apigen.Session
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.Agent == nil || *created.Agent != "owner" || created.Ward == nil || *created.Ward != "release" {
		t.Fatalf("create response: %s", body)
	}
	do(routes, http.MethodPost, "/api/sessions/"+string(created.Id)+"/leave-ward", `{}`, http.StatusConflict)
	if err := first.db.Close(); err != nil {
		t.Fatal(err)
	}

	second, _, _ := newAgentTestServer(t)
	second.db = open()
	t.Cleanup(func() { _ = second.db.Close() })
	routes = second.Routes()
	body = do(routes, http.MethodGet, "/api/sessions/"+string(created.Id), "", http.StatusOK)
	var detail apigen.Session
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Agent == nil || *detail.Agent != "owner" || detail.Ward == nil || *detail.Ward != "release" {
		t.Fatalf("reopened detail: %s", body)
	}
	body = do(routes, http.MethodGet, "/api/sessions", "", http.StatusOK)
	var list apigen.SessionList
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].Agent == nil || *list.Sessions[0].Agent != "owner" {
		t.Fatalf("reopened roster: %s", body)
	}
}
