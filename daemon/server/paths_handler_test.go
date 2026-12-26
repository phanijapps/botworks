package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/daemon/server/apigen"
)

// Q1: the paths route over the reader.
func TestQueryKnowledgePathsRoute(t *testing.T) {
	s := &Server{alaya: &fakeReader{}}
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.QueryKnowledgePaths(w, httptest.NewRequest(http.MethodPost, "/api/knowledge/graph/paths", strings.NewReader(body)))
		return w
	}
	w := post(`{"from": "Acme", "to": "pnpm", "max_hops": 2}`)
	var got apigen.KnowledgePaths
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("200 + no-store: %d %s", w.Code, w.Body.String())
	}
	if len(got.Paths) != 1 || len(got.Paths[0].Relationships) != 1 || got.Paths[0].Relationships[0].Realm == nil || *got.Paths[0].Relationships[0].Realm != "user" {
		t.Fatalf("the path with its edge (realm present on a realm-carrying write): %+v", got)
	}
	for _, bad := range []string{`{}`, `{"from": "x"}`, `{"from": "x", "to": "y", "max_hops": 9}`, `not json`} {
		if w := post(bad); w.Code != http.StatusBadRequest {
			t.Fatalf("%s → 400, got %d", bad, w.Code)
		}
	}
	if w := post(`{"from": "ghost", "to": "y"}`); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown endpoint → 404, got %d", w.Code)
	}
	s.alaya = nil
	if w := post(`{"from": "x", "to": "y"}`); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no reader → 503, got %d", w.Code)
	}
}
