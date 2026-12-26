package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand/skills"
)

type fakeSuggester struct {
	settings chat.SkillSuggestionsSettings
	status   string
	ranker   skills.Ranker
	refusal  error
	saved    *chat.SkillSuggestionsSettings
	asked    int
}

func (f *fakeSuggester) Current() (chat.SkillSuggestionsSettings, error) { return f.settings, nil }
func (f *fakeSuggester) Save(s chat.SkillSuggestionsSettings) error {
	f.saved = &s
	f.settings = s
	return nil
}
func (f *fakeSuggester) Resolve(string) (skills.Ranker, error) { f.asked++; return f.ranker, f.refusal }
func (f *fakeSuggester) Status(_ context.Context, s chat.SkillSuggestionsSettings) string {
	if !s.Enabled {
		return chat.SuggestionStatusOff // derived, as the real one derives it
	}
	if s.DecisionModel == "" {
		return chat.SuggestionStatusNoModel
	}
	return f.status
}

// warmRanker records that it was asked to load its model.
type warmRanker struct{ warmed chan struct{} }

func (w *warmRanker) Rank(context.Context, string, []skills.Candidate) (map[string]float64, error) {
	return nil, errors.New("never asked on this path")
}
func (w *warmRanker) Warm(context.Context) error { close(w.warmed); return nil }

func callJSON(t *testing.T, s *Server, handler http.HandlerFunc, method, body string) (int, map[string]any) {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, "http://localhost/api/skills/suggestions", nil)
	} else {
		req = httptest.NewRequest(method, "http://localhost/api/skills/suggestions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	handler(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// TestSkillSuggestionsRoute (U2): the decisions as they stand with the probed
// status; both saved at once; a decision model off this device refused as
// `not_local` and nothing written; a resolvable one warmed in the background;
// an unwired build answers 503 rather than pretending.
func TestSkillSuggestionsRoute(t *testing.T) {
	srv := newTestServer(nil, nil)
	if code, _ := callJSON(t, srv, srv.GetSkillSuggestions, http.MethodGet, ""); code != http.StatusServiceUnavailable {
		t.Fatalf("an unwired build answers 503, got %d", code)
	}
	get, put := srv.GetSkillSuggestions, srv.PutSkillSuggestions
	fake := &fakeSuggester{settings: chat.SkillSuggestionsSettings{Enabled: true}, status: chat.SuggestionStatusNoModel}
	srv.SetSkillSuggester(fake)
	code, body := callJSON(t, srv, get, http.MethodGet, "")
	if code != 200 || body["enabled"] != true || body["decision_model"] != "" || body["decision_model_status"] != "no_model" {
		t.Fatalf("GET: %d %v", code, body)
	}
	code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":false,"decision_model":""}`)
	if code != 200 || body["enabled"] != false || body["decision_model_status"] != "off" || fake.saved == nil || fake.saved.Enabled || fake.asked != 0 {
		t.Fatalf("off is saved at once, with no model to resolve: %d %v (asked %d)", code, body, fake.asked)
	}
	fake.refusal = errors.New("the decision model must be served on this device")
	code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":true,"decision_model":"cloud/big"}`)
	if code != 400 || body["code"] != "invalid_input" || fake.saved == nil || fake.saved.DecisionModel != "" {
		t.Fatalf("a model that cannot be resolved is refused, and nothing was saved: %d %v", code, body)
	}
	fake.refusal = chat.ErrNotLocal
	code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":true,"decision_model":"cloud/big"}`)
	if code != 400 || body["code"] != "not_local" || !strings.Contains(body["message"].(string), "on this device") || fake.saved.DecisionModel != "" {
		t.Fatalf("a model off this device is refused as not_local, by name: %d %v", code, body)
	}
	if code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":true,"decision_model":"`+strings.Repeat("x", 600)+`"}`); code != 400 || body["code"] != "invalid_input" {
		t.Fatalf("an overlong model name is refused before any lookup: %d %v", code, body)
	}
	if code, body = callJSON(t, srv, put, http.MethodPut, `{not json`); code != 400 {
		t.Fatalf("a body that is not JSON is refused: %d %v", code, body)
	}
	// both fields are one document: a missing enabled must not silence suggestions
	fake.refusal = nil
	before := fake.settings
	if code, body = callJSON(t, srv, put, http.MethodPut, `{"decision_model":""}`); code != 400 || body["code"] != "invalid_input" || fake.settings.Enabled != before.Enabled {
		t.Fatalf("a missing enabled is refused, and nothing is saved: %d %v", code, body)
	}
	if code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":true,"decision_model":"  "}`); code != 200 || body["decision_model"] != "" || fake.settings.DecisionModel != "" {
		t.Fatalf("a blank model is saved as none, trimmed as it is read: %d %v", code, body)
	}
	warmer := &warmRanker{warmed: make(chan struct{})}
	fake.refusal, fake.ranker, fake.status = nil, warmer, chat.SuggestionStatusReady
	code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":true,"decision_model":"ollama/decision"}`)
	if code != 200 || body["decision_model"] != "ollama/decision" || body["decision_model_status"] != "ready" || fake.saved == nil || fake.saved.DecisionModel != "ollama/decision" || !fake.saved.Enabled {
		t.Fatalf("a resolvable model is saved and reported ready: %d %v", code, body)
	}
	select {
	case <-warmer.warmed:
	case <-time.After(2 * time.Second):
		t.Fatal("saving a ready model warms it, in the background")
	}
	// a model that is not ready is saved, and not warmed: the send falls back until it is
	warmer = &warmRanker{warmed: make(chan struct{})}
	fake.ranker, fake.status = warmer, chat.SuggestionStatusNotInstalled
	if code, body = callJSON(t, srv, put, http.MethodPut, `{"enabled":true,"decision_model":"ollama/other"}`); code != 200 || body["decision_model_status"] != "not_installed" {
		t.Fatalf("a model the endpoint does not have is saved, and says so: %d %v", code, body)
	}
	select {
	case <-warmer.warmed:
		t.Fatal("a model that is not there is not warmed")
	case <-time.After(150 * time.Millisecond):
	}
}

// TestSkillSuggestionsRouteIsGuarded: on an exposed bind without a token, a
// remote caller cannot turn suggestions off — the operator at the machine can.
func TestSkillSuggestionsRouteIsGuarded(t *testing.T) {
	srv := newTestServer(nil, nil)
	fake := &fakeSuggester{settings: chat.SkillSuggestionsSettings{Enabled: true}, status: chat.SuggestionStatusNoModel}
	srv.SetSkillSuggester(fake)
	wasExposed, wasToken := exposedBind, srv.apiToken // named, so they do not shadow the flags they save
	exposedBind, srv.apiToken = true, ""
	defer func() { exposedBind, srv.apiToken = wasExposed, wasToken }()
	req := httptest.NewRequest(http.MethodPut, "http://localhost/api/skills/suggestions", strings.NewReader(`{"enabled":false,"decision_model":""}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.9:5000"
	rec := httptest.NewRecorder()
	srv.PutSkillSuggestions(rec, req)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusForbidden || body["code"] != "token_required" || fake.saved != nil {
		t.Fatalf("a remote caller on an exposed bind without a token is refused: %d %v (saved %v)", rec.Code, body, fake.saved)
	}
	if code, body := callJSON(t, srv, srv.PutSkillSuggestions, http.MethodPut, `{"enabled":false,"decision_model":""}`); code != 200 || fake.saved == nil {
		t.Fatalf("the operator at the machine needs no token: %d %v", code, body)
	}
}
