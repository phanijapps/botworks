package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A tiny fake daemon: enough of the contract to prove the generated
// client's plumbing — typed request bodies, decoded responses, a typed
// error. It imports nothing from daemon/server: this package is a leaf
// (go-rules 5.5b), and so is its test.
func fakeDaemon(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"service": "zbotd", "status": "ok", "version": "test"})
	})
	mux.HandleFunc("GET /api/ui/preferences", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"layout":{"left_mode":"rail"},"epoch":7}`))
	})
	mux.HandleFunc("PUT /api/ui/preferences", func(w http.ResponseWriter, r *http.Request) {
		var body PutUiPreferencesJSONBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("PUT body did not decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		if body.Epoch == 7 && body.Seq == 4 { // a greater (epoch, seq) than the stored 7/3
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"layout":{"left_mode":"rail"},"epoch":7,"seq":4}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"stale_write","message":"an older page's late write"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestClientDrivesTheContract(t *testing.T) {
	srv := fakeDaemon(t)
	c, err := NewClientWithResponses(srv.URL)
	if err != nil {
		t.Fatalf("NewClientWithResponses: %v", err)
	}
	ctx := context.Background()

	// GET /healthz — a decoded 200.
	h, err := c.GetHealthWithResponse(ctx)
	if err != nil || h.JSON200 == nil {
		t.Fatalf("GetHealth: err=%v json200=%v status=%v body=%s", err, h.JSON200, h.HTTPResponse.StatusCode, h.Body)
	}
	if h.JSON200.Status != HealthStatus("ok") {
		t.Fatalf("health status = %q, want ok", h.JSON200.Status)
	}

	// GET /api/ui/preferences — the reserved epoch arrives top-level; a GET
	// never carries a seq.
	g, err := c.GetUiPreferencesWithResponse(ctx)
	if err != nil || g.JSON200 == nil {
		t.Fatalf("GetUiPreferences: err=%v json200=%v", err, g.JSON200)
	}
	if g.JSON200.Epoch == nil || *g.JSON200.Epoch != 7 || g.JSON200.Seq != nil {
		t.Fatalf("GET = epoch %v seq %v, want epoch 7 and no seq", g.JSON200.Epoch, g.JSON200.Seq)
	}
	if g.JSON200.Layout == nil || g.JSON200.Layout.LeftMode == nil || *g.JSON200.Layout.LeftMode != UiPreferencesLayoutLeftModeRail {
		t.Fatalf("layout.left_mode = %+v, want rail", g.JSON200.Layout)
	}

	// PUT — a typed body (built from JSON: the generated struct nests
	// anonymous types), a typed error, and a typed 200 carrying the
	// accepted pair.
	var body PutUiPreferencesJSONRequestBody
	if err := json.Unmarshal([]byte(`{"layout":{"left_mode":"expanded"},"epoch":7,"seq":1}`), &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	body.Epoch, body.Seq = 7, 1 // stale against the stored 7/3
	stale, err := c.PutUiPreferencesWithResponse(ctx, body)
	if err != nil {
		t.Fatalf("PutUiPreferences (stale): %v", err)
	}
	if stale.JSON409 == nil || stale.JSON409.Code != "stale_write" {
		t.Fatalf("stale PUT = %+v, want a typed 409 stale_write (status %d)", stale.JSON409, stale.StatusCode())
	}
	body.Epoch, body.Seq = 7, 4 // greater than the stored 7/3
	ok, err := c.PutUiPreferencesWithResponse(ctx, body)
	if err != nil || ok.JSON200 == nil {
		t.Fatalf("PutUiPreferences (accepted): err=%v json200=%v", err, ok.JSON200)
	}
	if ok.JSON200.Epoch == nil || *ok.JSON200.Epoch != 7 || ok.JSON200.Seq == nil || *ok.JSON200.Seq != 4 {
		t.Fatalf("accepted PUT returned epoch %v seq %v, want the accepted pair 7/4", ok.JSON200.Epoch, ok.JSON200.Seq)
	}
}
