package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"zbot/daemon/server/apigen"
)

// D1: the whole-graph route over the reader — the flattened node, the
// stats, the bound, no-store, 503 without a reader.
func TestGetKnowledgeGraphRoute(t *testing.T) {
	s := &Server{alaya: &fakeReader{}}
	get := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.GetKnowledgeGraph(w, httptest.NewRequest(http.MethodGet, "/api/knowledge/graph"+q, nil), apigen.GetKnowledgeGraphParams{})
		return w
	}
	w := get("")
	var got apigen.KnowledgeGraph
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("200 + no-store: %d %s", w.Code, w.Body.String())
	}
	if len(got.Items) != 1 || got.Items[0].Name != "Acme" || got.Items[0].DegreeOut != 1 || got.Items[0].Records != 2 || *got.Items[0].Realm != "user" {
		t.Fatalf("the node flattened beside its degree and records: %+v", got.Items)
	}
	if got.Stats.Entities != 1 || got.Stats.ByRealm["user"] != 1 {
		t.Fatalf("the stats: %+v", got.Stats)
	}
	s.alaya = nil
	if w := get(""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no reader → 503, got %d", w.Code)
	}
}
