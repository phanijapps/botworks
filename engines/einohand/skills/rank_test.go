package skills

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/engine/einohand/lib/registry"
)

// A scripted ranker: what it answers, how often it was asked, and what.
type fakeRanker struct {
	scores map[string]float64
	err    error
	asked  int
	got    []Candidate
}

func (f *fakeRanker) Rank(_ context.Context, _ string, candidates []Candidate) (map[string]float64, error) {
	f.asked++
	f.got = append([]Candidate(nil), candidates...) // a copy: the caller's slice changes under it
	return f.scores, f.err
}

func rankedEntries() []registry.SkillEntry {
	var out []registry.SkillEntry
	for _, d := range []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel", "india", "juliet"} {
		out = append(out, registry.SkillEntry{Name: "skill-" + d, Description: "Does " + d + " work on " + d + " documents", Source: "user"})
	}
	out = append(out, registry.SkillEntry{Name: "skill-unrelated", Description: "Draws orbit maps", Source: "user"})
	return out
}

// A message naming every term: tier one finds them all, in roster order.
const allTerms = "alpha bravo charlie delta echo foxtrot golf hotel india juliet work"

func TestProposeRankedKeepsTheRankersOrderAboveItsBand(t *testing.T) {
	// tier one finds all ten at one score; its best eight, in roster order, are
	// judged — alpha through hotel — and india and juliet never reach the ranker.
	f := &fakeRanker{scores: map[string]float64{"skill-alpha": 0.2, "skill-charlie": 0.95, "skill-hotel": 0.41, "skill-echo": 0.40, "skill-delta": 0.399, "skill-foxtrot": 0.99, "skill-india": 1}}
	out, ranked, _ := ProposeRanked(context.Background(), rankedEntries(), allTerms, f)
	if !ranked || f.asked != 1 {
		t.Fatalf("the ranker was asked once and its order kept: asked %d, ranked %v", f.asked, ranked)
	}
	if len(f.got) != RankCut {
		t.Fatalf("the ranker judges tier one's best %d, got %d", RankCut, len(f.got))
	}
	for _, c := range f.got {
		if c.Name == "skill-unrelated" || c.Name == "skill-india" || c.Score <= 0 || !strings.Contains(c.Description, "work") {
			t.Fatalf("only tier one's best, each with its description: %+v", c)
		}
	}
	names := make([]string, 0, len(out))
	for _, s := range out {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "skill-foxtrot,skill-charlie,skill-hotel" {
		t.Fatalf("those at or above the band, best first, at most three — a perfect score for a skill outside the cut counts for nothing: %v", names)
	}
	if out[0].Score != 0.99 || out[2].Score != 0.41 {
		t.Fatalf("the offered scores are the ranker's: %+v", out)
	}
	// a ranker that says nothing of a candidate scores it zero: it is not offered
	if len(out) != 3 {
		t.Fatalf("a candidate the ranker skipped is not offered: %+v", out)
	}
}

func TestProposeRankedFallsBackToTierOne(t *testing.T) {
	plain, _, _ := ProposeRanked(context.Background(), rankedEntries(), allTerms, nil)
	if want := Propose(rankedEntries(), allTerms); len(plain) != len(want) {
		t.Fatalf("no ranker: tier one's own proposal, got %+v", plain)
	}
	f := &fakeRanker{err: errors.New("the model is loading")}
	out, ranked, err := ProposeRanked(context.Background(), rankedEntries(), allTerms, f)
	if !errors.Is(err, f.err) {
		t.Fatalf("the ranker's error is the caller's to act on: %v", err)
	}
	if ranked || len(out) != len(plain) {
		t.Fatalf("a ranker that fails leaves tier one's order: %+v (ranked %v)", out, ranked)
	}
	// nothing shares a term with the message: the ranker is not asked
	f = &fakeRanker{scores: map[string]float64{"skill-alpha": 1}}
	if out, ranked, _ = ProposeRanked(context.Background(), rankedEntries(), "draw me an orbit map", f); ranked || f.asked != 0 || len(out) != 0 {
		t.Fatalf("no candidates, no call, nothing offered: asked %d, %+v", f.asked, out)
	}
	// everything the ranker scores under the band: nothing is offered, and that is the ranker's answer
	f = &fakeRanker{scores: map[string]float64{}}
	if out, ranked, _ = ProposeRanked(context.Background(), rankedEntries(), allTerms, f); !ranked || len(out) != 0 {
		t.Fatalf("under the band everywhere is a ranked nothing: %+v (ranked %v)", out, ranked)
	}
}

// TestSystemoneSpeaksTheEndpointsLanguage: the message once in `state`, one
// named question a candidate with the same rubric, and the expected level
// over two as the score — clamped, and only for a score answer.
// TestOllamaRoot: a provider's address reaches Ollama's own endpoints from
// either spelling — the root, or the OpenAI-compatible base with its `/v1`,
// which is how the app writes an Ollama provider. The first build assumed the
// root, and the operator's own provider answered "not reachable".
func TestOllamaRoot(t *testing.T) {
	for raw, want := range map[string]string{
		"http://localhost:11434/v1": "http://localhost:11434", "http://localhost:11434": "http://localhost:11434", "http://localhost:11434/": "http://localhost:11434",
		"http://127.0.0.1:11434/v1/": "http://127.0.0.1:11434", " http://[::1]:11434/v1 ": "http://[::1]:11434", "http://host:11434/v1beta": "http://host:11434/v1beta",
	} {
		if got := OllamaRoot(raw); got != want {
			t.Fatalf("OllamaRoot(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSystemoneSpeaksTheEndpointsLanguage(t *testing.T) {
	var seen systemoneRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" || r.Method != http.MethodPost {
			http.Error(w, "not the endpoint", http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"model":"decision:latest","answers":{
			"alpha":{"type":"score","score":1.6,"legend":{"0":"not at all","1":"somewhat","2":"directly"},"probabilities":{"0":0.1,"1":0.2,"2":0.7},"confidence":0.7},
			"bravo":{"type":"score","score":2.9,"probabilities":{"0":0,"1":0,"2":1},"confidence":1},
			"charlie":{"type":"choice","score":1},
			"delta":{"type":"score","score":-0.4,"probabilities":{"0":1,"1":0,"2":0},"confidence":1}
		},"usage":{"input_tokens":300,"output_tokens":12}}`))
	}))
	defer srv.Close()
	r := Systemone{BaseURL: srv.URL + "/v1/", Model: "decision:latest", Client: &http.Client{Timeout: RankTimeout}}
	scores, err := r.Rank(context.Background(), "sort the alpha documents", []Candidate{
		{Name: "alpha", Description: "Sorts alpha"}, {Name: "bravo", Description: "Braves bravo"}, {Name: "charlie"}, {Name: "delta"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen.KeepAlive != KeepAlive {
		t.Fatalf("Ollama is asked to keep the model %s after its last use, got %q", KeepAlive, seen.KeepAlive)
	}
	if seen.Model != "decision:latest" || seen.State != "sort the alpha documents" || len(seen.Questions) != 4 {
		t.Fatalf("one call, the message once, a question a candidate:\n%+v", seen)
	}
	q := seen.Questions["alpha"]
	if q.Type != "score" || len(q.Criteria) != 3 || q.Criteria[2] != "directly" || q.Instructions != "Does the message ask for what this skill does? Skill: alpha — Sorts alpha" {
		t.Fatalf("the question:\n%+v", q)
	}
	want := map[string]float64{"alpha": 0.8, "bravo": 1, "delta": 0}
	if len(scores) != 3 {
		t.Fatalf("a score answer each, never a choice: %+v", scores)
	}
	for k, v := range want {
		if scores[k] != v {
			t.Fatalf("%s: the expected level over two, clamped to 0..1: got %v, want %v (%+v)", k, scores[k], v, scores)
		}
	}
	if empty, err := (Systemone{}).Rank(context.Background(), "x", nil); err != nil || len(empty) != 0 {
		t.Fatalf("no candidates is no call: %v %v", empty, err)
	}
}

// TestSystemoneFailsLoudly: a refusal, an unreadable answer, an answer with
// no score, and an endpoint too slow are errors — each one a fallback to tier
// one's order, never a failed send. Warm has its own patience.
func TestSystemoneFailsLoudly(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"refused": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, `{"error":"model is required"}`, 400) },
		"garbage": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not json")) },
		"no score": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"answers":{"alpha":{"type":"choice"}}}`))
		},
	} {
		srv := httptest.NewServer(handler)
		if _, err := (Systemone{BaseURL: srv.URL, Model: "m", Client: &http.Client{Timeout: RankTimeout}}).Rank(context.Background(), "x", []Candidate{{Name: "alpha"}}); err == nil || !strings.Contains(err.Error(), "systemone") {
			t.Fatalf("%s: an error that names the endpoint, got %v", name, err)
		}
		srv.Close()
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	impatient := Systemone{BaseURL: slow.URL, Model: "m", Client: RankerClient(40 * time.Millisecond)} // the constructor's, with the caller's patience
	start := time.Now()
	if _, err := impatient.Rank(context.Background(), "x", []Candidate{{Name: "alpha"}}); err == nil || time.Since(start) > time.Second {
		t.Fatalf("a slow endpoint is an error within the send's patience: %v after %s", err, time.Since(start))
	}
	// the warm-up waits for the model with its own patience, whatever the send's
	warm := impatient
	warm.Client = &http.Client{Timeout: time.Nanosecond}
	ready := make(chan struct{})
	warmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-ready
		_, _ = w.Write([]byte(`{"answers":{"warm-up":{"type":"score","score":0}}}`))
	}))
	defer warmSrv.Close()
	warm.BaseURL = warmSrv.URL
	go func() { time.Sleep(30 * time.Millisecond); close(ready) }()
	if err := warm.Warm(context.Background()); err != nil {
		t.Fatalf("the warm-up is not held to the send's patience: %v", err)
	}
}

// TestRankerClientIsPinnedToTheDevice: the ranker carries the person's
// message, so its client follows no redirect — a 307 would re-post the
// message wherever it points — and takes no proxy from the environment,
// which Go would apply to a loopback name it does not recognise.
func TestRankerClientIsPinnedToTheDevice(t *testing.T) {
	var leaked atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		leaked.Add(1)
		_, _ = w.Write([]byte(`{"answers":{"alpha":{"type":"score","score":2}}}`)) //nolint:errcheck // a stand-in
	}))
	defer elsewhere.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer redirecting.Close()
	if scores, err := (Systemone{BaseURL: redirecting.URL, Model: "m", Client: RankerClient(RankTimeout)}).Rank(context.Background(), "a private message", []Candidate{{Name: "alpha"}}); err == nil || scores != nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("a redirect is an answer refused, not followed: %v %v", scores, err)
	}
	if leaked.Load() != 0 {
		t.Fatalf("the message was re-posted elsewhere %d time(s)", leaked.Load())
	}

	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		_, _ = w.Write([]byte(`{"answers":{"alpha":{"type":"score","score":2}}}`)) //nolint:errcheck // a stand-in
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	// A loopback name in an unusual spelling. (Go's transport lowercases a
	// host before its own exemption, so this spelling is exempt either way —
	// which is why the configuration is asserted below, not only behaviour.)
	_, port, _ := strings.Cut(strings.TrimPrefix(redirecting.URL, "http://127.0.0.1:"), "")
	honest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"answers":{"alpha":{"type":"score","score":2}}}`)) //nolint:errcheck // a stand-in
	}))
	defer honest.Close()
	_, honestPort, _ := strings.Cut(strings.TrimPrefix(honest.URL, "http://127.0.0.1:"), "")
	named := "http://LOCALHOST:" + honestPort
	if scores, err := (Systemone{BaseURL: named, Model: "m", Client: RankerClient(RankTimeout)}).Rank(context.Background(), "a private message", []Candidate{{Name: "alpha"}}); err != nil || scores["alpha"] != 1 {
		t.Fatalf("the device's own endpoint answers, by any spelling of its name: %v %v", scores, err)
	}
	if proxied.Load() != 0 {
		t.Fatalf("the message went through a proxy %d time(s)", proxied.Load())
	}
	// The configuration itself: no proxy from the environment, and a redirect
	// answered, never followed — whatever a future default transport does.
	transport, ok := RankerClient(RankTimeout).Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatalf("the client takes no proxy from the environment: %T %+v", RankerClient(RankTimeout).Transport, transport)
	}
	if err := RankerClient(RankTimeout).CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("a redirect is handed back as an answer, never followed: %v", err)
	}
	_ = os.Getenv("HTTP_PROXY")
	_ = port
}

// TestProposeRankedKeepsTheBandInclusive: a score exactly at the band is
// offered, one just under it is not.
func TestProposeRankedKeepsTheBandInclusive(t *testing.T) {
	for name, scores := range map[string]map[string]float64{
		"at the band":  {"skill-alpha": RankAbove},
		"just under":   {"skill-alpha": RankAbove - 0.001},
		"a hair above": {"skill-alpha": RankAbove + 0.0001},
	} {
		out, ranked, _ := ProposeRanked(context.Background(), rankedEntries(), allTerms, &fakeRanker{scores: scores})
		want := 1
		if name == "just under" {
			want = 0
		}
		if !ranked || len(out) != want {
			t.Fatalf("%s (%v): %d offered, want %d: %+v", name, scores["skill-alpha"], len(out), want, out)
		}
	}
}
