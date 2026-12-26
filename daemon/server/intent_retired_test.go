package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"zbot/engine/einohand/lib/providers"
)

// TestIntentAnalysisEndpointsAreRetired (38a): the analyst's settings and
// probe endpoints are gone from the contract — an unmounted route answers
// 404, where the hand build answered 200 with "off for this build" and
// 503. (A mutating request carries the JSON content type, as the guard
// requires, so it reaches routing.)
func TestIntentAnalysisEndpointsAreRetired(t *testing.T) {
	srv := newTestServer(nil, providers.NewCatalog())
	daemon := httptest.NewServer(srv.Routes())
	defer daemon.Close()
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/intent-analysis"},
		{http.MethodPut, "/api/intent-analysis"},
		{http.MethodPost, "/api/intent-analysis/test"},
	} {
		res := doJSON(t, tc.method, daemon.URL+tc.path, "")
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %s: %d, want 404 — the endpoint is retired", tc.method, tc.path, res.StatusCode)
		}
	}
}
