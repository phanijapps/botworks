package einohand

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/providers"
)

func TestLocalWardModelRefusesRedirect(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer target.Close()
	var called atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Store(true)
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer provider.Close()
	eng := New(Deps{})
	model, err := eng.newModel(t.Context(), providers.Provider{BaseURL: provider.URL + "/v1"}, "fixture", "model", true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = model.Generate(t.Context(), []*schema.Message{schema.UserMessage("fixture")})
	if !called.Load() || redirected.Load() || err == nil {
		t.Fatalf("local redirect: called=%v redirected=%v err=%v", called.Load(), redirected.Load(), err)
	}
}

func TestUnownedRunRefreshChecksWardPolicyBeforeReading(t *testing.T) {
	h := newHarness(t)
	e := h.start()
	if err := h.st.CreateResearchSession("active-ward", "Test", "", "notes"); err != nil {
		t.Fatal(err)
	}
	e.deps.RunPrep = &RootPrep{
		WardLocalOnly: func(string) (bool, error) { return true, nil },
		WardFiles:     wardPromptFixture{},
	}
	_, err := e.currentWardRules(resolvedRequest{sessionID: "active-ward"})
	if err == nil || !strings.Contains(err.Error(), "now requires local-only execution") {
		t.Fatalf("expected to refuse cloud refresh before reading protected rules, got %v", err)
	}
}
