package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/skills"
)

func suggesterAt(t *testing.T, lookup func(string) (providers.Provider, error)) (*SkillSuggester, string) {
	t.Helper()
	home := t.TempDir()
	return NewSkillSuggester(home, lookup), home
}

// TestSuggestionsDefaultsAndRoundTrip (U2): a missing file is the defaults —
// suggestions on, no decision model; both decisions round-trip through one
// atomic write; a file that cannot be read is an error, never a silent default.
func TestSuggestionsDefaultsAndRoundTrip(t *testing.T) {
	s, home := suggesterAt(t, func(string) (providers.Provider, error) { return providers.Provider{}, errors.New("no provider") })
	current, err := s.Current()
	if err != nil || !current.Enabled || current.DecisionModel != "" {
		t.Fatalf("a missing file is the defaults: %+v %v", current, err)
	}
	if _, err := os.Stat(filepath.Join(home, "config", SkillSuggestionsFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading does not create the file: %v", err)
	}
	if err := s.Save(SkillSuggestionsSettings{Enabled: false, DecisionModel: "ollama/decision"}); err != nil {
		t.Fatal(err)
	}
	current, err = s.Current()
	if err != nil || current.Enabled || current.DecisionModel != "ollama/decision" {
		t.Fatalf("both decisions round-trip: %+v %v", current, err)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "config", SkillSuggestionsFile))
	if strings.Contains(string(raw), ".tmp") || !strings.Contains(string(raw), "\"enabled\": false") {
		t.Fatalf("written in place, as the document:\n%s", raw)
	}
	// a later read sees a later write: nothing is cached
	if err := s.Save(SkillSuggestionsSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if current, err = s.Current(); err != nil || !current.Enabled || current.DecisionModel != "" {
		t.Fatalf("a save replaces both decisions: %+v %v", current, err)
	}
	if err := os.WriteFile(s.path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Current(); err == nil {
		t.Fatal("a file that cannot be read is an error")
	}
}

// TestDecisionModelStaysOnThisDevice: the ranker reads people's messages, so
// only a model served on this machine resolves — localhost and loopback
// addresses, nothing off the box, whoever names it.
func TestDecisionModelStaysOnThisDevice(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost:11434": true, "http://127.0.0.1:11434": true, "http://[::1]:11434": true, "127.0.0.1": true,
		"http://192.168.1.20:11434": false, "https://ollama.com": false, "http://user:pw@127.0.0.1:11434": true, "http://example.com/ollama": false, "": false,
		"127.0.0.1:11434@evil.com": false, "http://LOCALHOST:11434": true, "localhost:11434": true,
	} {
		if got := IsLoopbackURL(raw); got != want {
			t.Fatalf("IsLoopbackURL(%q) = %v, want %v", raw, got, want)
		}
	}
	s, _ := suggesterAt(t, func(name string) (providers.Provider, error) {
		switch name {
		case "ollama":
			return providers.Provider{Name: "ollama", BaseURL: "http://127.0.0.1:11434"}, nil
		case "cloud":
			return providers.Provider{Name: "cloud", BaseURL: "https://api.example.com/v1"}, nil
		}
		return providers.Provider{}, errors.New("no such provider")
	})
	for _, ref := range []string{"decision", "ollama/", "/decision", "unknown/decision"} {
		if r, err := s.Resolve(ref); err == nil || r != nil {
			t.Fatalf("%q does not resolve: %v %v", ref, r, err)
		}
	}
	if r, err := s.Resolve("cloud/big-model"); r != nil || !errors.Is(err, ErrNotLocal) {
		t.Fatalf("a model off this device is refused as not local: %v %v", r, err)
	}
	r, err := s.Resolve("ollama/decision:latest")
	if err != nil {
		t.Fatal(err)
	}
	local, ok := r.(*skills.Systemone)
	if !ok || local.BaseURL != "http://127.0.0.1:11434" || local.Model != "decision:latest" || local.Client.Timeout != skills.RankTimeout {
		t.Fatalf("a local model resolves to the ranker, with the send's patience: %+v", r)
	}
}

// names is a decision as the Log would list it.
func names(offered []skills.Suggestion) string {
	out := make([]string, 0, len(offered))
	for _, s := range offered {
		out = append(out, s.Name)
	}
	return strings.Join(out, ",")
}

// offerAt saves decisions and asks the proposer, as the service does on a
// send after the operator has chosen.
func offerAt(s *SkillSuggester, entries []registry.SkillEntry, message string, settings SkillSuggestionsSettings) ([]skills.Suggestion, int) {
	if err := s.Save(settings); err != nil {
		panic(err)
	}
	offered, tier := s.Offer(context.Background(), entries, message)
	return offered, tier
}

// systemoneStub plays Ollama: its model list, and a score answer per name —
// the scores from 0 to 1, turned into the rubric's levels on the wire.
func systemoneStub(t *testing.T, tags []string, scores map[string]float64, delay time.Duration) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			list := make([]string, 0, len(tags))
			for _, n := range tags {
				list = append(list, `{"name":"`+n+`"}`)
			}
			_, _ = w.Write([]byte(`{"models":[` + strings.Join(list, ",") + `]}`)) //nolint:errcheck // a stand-in; a failed write fails the test loudly
		case "/v1/systemone":
			time.Sleep(delay)
			answers := make([]string, 0, len(scores))
			for name, score := range scores {
				answers = append(answers, `"`+name+`":{"type":"score","score":`+strconv.FormatFloat(score*float64(len(skills.Rubric)-1), 'f', -1, 64)+`}`)
			}
			_, _ = w.Write([]byte(`{"answers":{` + strings.Join(answers, ",") + `}}`)) //nolint:errcheck // as above
		default:
			http.Error(w, "not ollama", http.StatusNotFound)
		}
	}))
}

func suggestionEntries() []registry.SkillEntry {
	var out []registry.SkillEntry
	for _, d := range []string{"alpha", "bravo", "charlie"} {
		out = append(out, registry.SkillEntry{Name: "skill-" + d, Description: "Does " + d + " work on " + d + " documents", Source: "user"})
	}
	return out
}

// honestLookup knows a local Ollama and a provider off the box, and nothing else.
func honestLookup(local string) func(string) (providers.Provider, error) {
	// the local provider carries the OpenAI-compatible `/v1`, as the app writes it
	if !strings.HasSuffix(local, "/v1") {
		local = strings.TrimSuffix(local, "/") + "/v1"
	}
	return func(name string) (providers.Provider, error) {
		switch name {
		case "ollama":
			return providers.Provider{Name: "ollama", BaseURL: local}, nil
		case "cloud":
			return providers.Provider{Name: "cloud", BaseURL: "https://api.example.com/v1"}, nil
		}
		return providers.Provider{}, errors.New("no such provider")
	}
}

// TestOfferFollowsTheOperatorsDecisions: off is no offer; the default is the
// built-in ranker's own; a decision model's order is tier two; a model off
// this device, or one that cannot be resolved, leaves the built-in order,
// never a failed send; and the status says which.
func TestOfferFollowsTheOperatorsDecisions(t *testing.T) {
	// the stub answers scores from 0 to 1 — alpha 1.0, bravo 0, charlie 0.3: only alpha clears the 0.4 band
	stub := systemoneStub(t, []string{"decision:latest", "other:latest"}, map[string]float64{"skill-alpha": 1.0, "skill-bravo": 0.0, "skill-charlie": 0.3}, 0)
	defer stub.Close()
	s, _ := suggesterAt(t, honestLookup(stub.URL))
	entries, message := suggestionEntries(), "alpha bravo charlie work"
	plain := names(skills.Propose(entries, message))
	if plain == "" {
		t.Fatal("the fixture offers something at tier one")
	}
	if got, tier := s.Offer(context.Background(), entries, message); names(got) != plain || tier != 1 {
		t.Fatalf("the default is the built-in ranker's own offer: %q tier %d", names(got), tier)
	}
	if st := s.Status(context.Background(), SkillSuggestionsSettings{Enabled: true}); st != SuggestionStatusNoModel {
		t.Fatalf("on with no model: %s", st)
	}
	if st := s.Status(context.Background(), SkillSuggestionsSettings{}); st != SuggestionStatusOff {
		t.Fatalf("off: %s", st)
	}
	if got, tier := offerAt(s, entries, message, SkillSuggestionsSettings{Enabled: true}); names(got) != plain || tier != 1 {
		t.Fatalf("no decision model: tier one, got tier %d: %q", tier, names(got))
	}
	ranked := SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/decision"}
	if st := s.Status(context.Background(), ranked); st != SuggestionStatusReady {
		t.Fatalf("a local model the endpoint lists is ready: %s", st)
	}
	got, tier := offerAt(s, entries, message, ranked)
	if tier != 2 || names(got) != "skill-alpha" {
		t.Fatalf("the decision model's order, at its band: tier %d, %q", tier, names(got))
	}
	if st := s.Status(context.Background(), SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/missing"}); st != SuggestionStatusNotInstalled {
		t.Fatalf("a model the endpoint does not have: %s", st)
	}
	if got, tier := offerAt(s, entries, message, SkillSuggestionsSettings{Enabled: false}); len(got) != 0 || tier != 0 {
		t.Fatalf("off is no offer at all: %q tier %d", names(got), tier)
	}
	if got, tier := s.Offer(context.Background(), entries, message); len(got) != 0 || tier != 0 {
		t.Fatalf("the proposer reads the file as it is now: %q tier %d", names(got), tier)
	}
	// a model off this device never ranks, and says so by name
	offbox := SkillSuggestionsSettings{Enabled: true, DecisionModel: "cloud/big"}
	if st := s.Status(context.Background(), offbox); st != SuggestionStatusNotLocal {
		t.Fatalf("a model served off this device: %s", st)
	}
	if got, tier := offerAt(s, entries, message, offbox); names(got) != plain || tier != 1 {
		t.Fatalf("a model off this device leaves the built-in order: tier %d, %q", tier, names(got))
	}
	// a provider that is not there
	if st := s.Status(context.Background(), SkillSuggestionsSettings{Enabled: true, DecisionModel: "elsewhere/big"}); st != SuggestionStatusNotReachable {
		t.Fatalf("a provider that is not there: %s", st)
	}
	if got, tier := offerAt(s, entries, message, SkillSuggestionsSettings{Enabled: true, DecisionModel: "elsewhere/big"}); names(got) != plain || tier != 1 {
		t.Fatalf("a model that cannot be resolved leaves the built-in order: tier %d, %q", tier, names(got))
	}
}

func TestOfferFallsBackWhenTheModelIsSlowOrDown(t *testing.T) {
	entries, message := suggestionEntries(), "alpha bravo charlie work"
	plain := names(skills.Propose(entries, message))
	// slow: the send waits no longer than the ranker's patience
	slow := systemoneStub(t, []string{"decision:latest"}, map[string]float64{"skill-alpha": 1.0}, skills.RankTimeout+2*time.Second)
	defer slow.Close()
	s, _ := suggesterAt(t, honestLookup(slow.URL))
	start := time.Now()
	if got, tier := offerAt(s, entries, message, SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/decision:latest"}); tier != 1 || names(got) != plain {
		t.Fatalf("a slow model leaves the built-in order: tier %d, %q", tier, names(got))
	}
	if waited := time.Since(start); waited > skills.RankTimeout+time.Second {
		t.Fatalf("and no longer than the send's patience: waited %s", waited)
	}
	// down: the endpoint is not there at all
	closed := systemoneStub(t, nil, nil, 0)
	closed.Close()
	s, _ = suggesterAt(t, honestLookup(closed.URL))
	if got, tier := offerAt(s, entries, message, SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/decision"}); tier != 1 || names(got) != plain {
		t.Fatalf("a model that is down leaves the built-in order: tier %d, %q", tier, names(got))
	}
	if st := s.Status(context.Background(), SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/decision"}); st != SuggestionStatusNotReachable {
		t.Fatalf("and its status says so: %s", st)
	}
	// a settings file that cannot be read is the defaults, never a silenced send
	s, home := suggesterAt(t, honestLookup(closed.URL))
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config", SkillSuggestionsFile), []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, tier := s.Offer(context.Background(), entries, message); tier != 1 || names(got) != plain {
		t.Fatalf("a broken file is read as its defaults: tier %d, %q", tier, names(got))
	}
}

// recordedOllama plays Ollama with a memory: it answers its model list, and
// remembers the state of every question — taking `delay` to answer each, as a
// cold model does.
type recordedOllama struct {
	*httptest.Server
	mu     sync.Mutex
	states []string
}

func newRecordedOllama(t *testing.T, delay time.Duration) *recordedOllama {
	t.Helper()
	o := &recordedOllama{}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"decision:latest"}]}`)) //nolint:errcheck // a stand-in
		case "/v1/systemone":
			var req struct {
				State     string                     `json:"state"`
				Questions map[string]json.RawMessage `json:"questions"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			o.mu.Lock()
			o.states = append(o.states, req.State)
			o.mu.Unlock()
			time.Sleep(delay)
			// an answer for each question asked: the warm-up's, alpha's, and nothing much for the rest
			answers := make([]string, 0, len(req.Questions))
			for name := range req.Questions {
				score := 0
				if name == "warm-up" || name == "skill-alpha" {
					score = 2
				}
				answers = append(answers, fmt.Sprintf("%q:{\"type\":\"score\",\"score\":%d}", name, score))
			}
			_, _ = w.Write([]byte(`{"answers":{` + strings.Join(answers, ",") + `}}`)) //nolint:errcheck // as above
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *recordedOllama) asked(state string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, s := range o.states {
		if s == state {
			n++
		}
	}
	return n
}

// TestAColdModelIsWarmedAfterAFailedSend (the operator's second morning): a
// send gives the ranker its patience and lets go, and Ollama drops the load
// with the connection — measured: abandoned at 1.5 s, the model stays
// unloaded. So the load is asked for again in the background, where there is
// patience for it, once a minute at most; the send itself fell back.
func TestAColdModelIsWarmedAfterAFailedSend(t *testing.T) {
	cold := newRecordedOllama(t, skills.RankTimeout+300*time.Millisecond)
	s, _ := suggesterAt(t, honestLookup(cold.URL))
	entries, message := suggestionEntries(), "alpha bravo charlie work"
	plain := names(skills.Propose(entries, message))
	settings := SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/decision"}
	start := time.Now()
	if got, tier := offerAt(s, entries, message, settings); tier != 1 || names(got) != plain {
		t.Fatalf("a cold model leaves the built-in order: tier %d, %q", tier, names(got))
	}
	if waited := time.Since(start); waited > skills.RankTimeout+time.Second {
		t.Fatalf("and the send does not wait for the load: %s", waited)
	}
	deadline := time.Now().Add(skills.RankTimeout + 4*time.Second)
	for time.Now().Before(deadline) && cold.asked(skills.WarmUpState) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if n := cold.asked(skills.WarmUpState); n != 1 {
		t.Fatalf("the load is asked for once, in the background: %d", n)
	}
	// a second cold send within the minute falls back again, and does not ask twice
	if got, tier := offerAt(s, entries, message, settings); tier != 1 || names(got) != plain {
		t.Fatalf("still cold, still the built-in order: tier %d, %q", tier, names(got))
	}
	time.Sleep(300 * time.Millisecond) // long enough for a second warm-up to arrive, were one asked for
	if n := cold.asked(skills.WarmUpState); n != 1 {
		t.Fatalf("at most once a minute: %d warm-ups", n)
	}
	// a message with nothing to offer never asks the ranker, and so never warms it
	if got, tier := s.Offer(context.Background(), entries, "draw me an orbit map"); len(got) != 0 || cold.asked(skills.WarmUpState) != 1 {
		t.Fatalf("nothing to offer, nothing to warm: %q tier %d, warm-ups %d", names(got), tier, cold.asked(skills.WarmUpState))
	}
}

// TestWarmAtStart: a configured decision model is loaded as the daemon
// starts, so the first message does not find it cold; with suggestions off or
// no model chosen there is nothing to load, and nothing fails.
func TestWarmAtStart(t *testing.T) {
	ollama := newRecordedOllama(t, 0)
	s, _ := suggesterAt(t, honestLookup(ollama.URL))
	entries, message := suggestionEntries(), "alpha bravo charlie work"
	if err := s.Warm(context.Background()); err != nil || ollama.asked(skills.WarmUpState) != 0 {
		t.Fatalf("no model chosen: nothing to load, no error: %v", err)
	}
	if err := s.Save(SkillSuggestionsSettings{Enabled: false, DecisionModel: "ollama/decision"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Warm(context.Background()); err != nil || ollama.asked(skills.WarmUpState) != 0 {
		t.Fatalf("suggestions off: nothing to load, no error: %v", err)
	}
	if err := s.Save(SkillSuggestionsSettings{Enabled: true, DecisionModel: "ollama/decision"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Warm(context.Background()); err != nil || ollama.asked(skills.WarmUpState) != 1 {
		t.Fatalf("a configured model is loaded at start: %v (%d warm-ups)", err, ollama.asked(skills.WarmUpState))
	}
	// and having been warmed, the first message ranks
	if got, tier := s.Offer(context.Background(), entries, message); tier != 2 || names(got) != "skill-alpha" {
		t.Fatalf("the first message ranks: tier %d, %q", tier, names(got))
	}
	// a model that cannot be resolved is an error at start, and says so
	if err := s.Save(SkillSuggestionsSettings{Enabled: true, DecisionModel: "elsewhere/big"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Warm(context.Background()); err == nil {
		t.Fatal("a model that cannot be resolved is an error at start, not a silence")
	}
}
