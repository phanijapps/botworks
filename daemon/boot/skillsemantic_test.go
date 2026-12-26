package boot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
)

// The semantic fields' writer, wired (35b): the cheapest configured
// model answers one completion per skill through its provider's own
// endpoint; a run's rows start it and carry the result. Tests first
// (failed on alpha-hand b7715c9: newSemanticWriter undefined).

// chatTrip answers chat completions with one JSON object naming the
// skill and records every request's model.
type chatTrip struct {
	hits   atomic.Int32
	mu     sync.Mutex
	models []string
}

func (c *chatTrip) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c.hits.Add(1)
	name := "unknown"
	for _, m := range body.Messages {
		if i := strings.Index(m.Content, "name: "); i >= 0 {
			line := m.Content[i+len("name: "):]
			name, _, _ = strings.Cut(line, "\n")
		}
	}
	c.mu.Lock()
	c.models = append(c.models, body.Model)
	c.mu.Unlock()
	answer, _ := json.Marshal(map[string]any{
		"semantic_meaning": "what " + name + " is for",
		"usecases":         []string{"for " + name},
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": string(answer)}, "finish_reason": "stop"}},
		"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
	})
}

// semanticFixture is a home with two user skills, one configured
// provider (the trip's server), and its catalog entry.
type semanticFixture struct {
	home   string
	trip   *chatTrip
	store  *providers.Store
	kit    *engineKit
	models []providers.Model
}

func newSemanticFixture(t *testing.T) *semanticFixture {
	t.Helper()
	home := t.TempDir()
	writeSkillMD(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "alpha", "the user's alpha")
	writeSkillMD(t, filepath.Join(home, "skills", "beta", "SKILL.md"), "beta", "the user's beta")
	trip := &chatTrip{}
	server := httptest.NewServer(trip)
	t.Cleanup(server.Close)
	paths := config.NewPaths(home)
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: server.URL + "/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	// a non-Ollama provider's listing is never stamped (round 1, P1-1)
	models := []providers.Model{{ID: "m", ToolsKnown: true, SupportsTools: true}, {ID: "pricier", ToolsKnown: true, SupportsTools: true}}
	return &semanticFixture{home: home, trip: trip, store: store, kit: &engineKit{}, models: models}
}

func (f *semanticFixture) index(t *testing.T) []registry.SkillEntry {
	t.Helper()
	entries, err := readSkillIndex(SkillIndexPath(f.home))
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func (f *semanticFixture) byName(t *testing.T, name string) registry.SkillEntry {
	for _, e := range f.index(t) {
		if e.Name == name {
			return e
		}
	}
	return registry.SkillEntry{}
}

func waitIndex(t *testing.T, f *semanticFixture, wantHits int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if f.trip.hits.Load() == wantHits {
			// the response is written before the index: give it a moment
			deadline2 := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline2) {
				if e := f.byName(t, "beta"); e.SemanticMeaning != "" || wantHits == 0 {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			t.Fatalf("the index never gained the fields: %+v", f.index(t))
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d requests", f.trip.hits.Load(), wantHits)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSkillSemanticWriterAsksTheCheapestModel(t *testing.T) {
	ctx := context.Background()
	f := newSemanticFixture(t)
	catalog := providers.NewCatalog()
	catalog.Set("p", f.models)
	f.kit.catalog = catalog
	if _, err := writeSkillIndex(ctx, f.home, nil); err != nil {
		t.Fatal(err)
	}
	// the bundled snapshot is loaded, but a loopback address binds to no
	// vendor — nothing publishes a price; the override names the model
	w := newSemanticWriter(ctx, f.home, f.kit, f.store, "p/m", nil)
	rows := skillRowsFor(f.home, f.kit, w)
	rows("s") // a run starts the writer in the background; nothing waits
	waitIndex(t, f, 2)
	for _, name := range []string{"alpha", "beta"} {
		if e := f.byName(t, name); e.SemanticMeaning != "what "+name+" is for" || len(e.UseCases) != 1 {
			t.Fatalf("%s = %+v", name, e)
		}
	}
	f.trip.mu.Lock()
	models := append([]string(nil), f.trip.models...)
	f.trip.mu.Unlock()
	if len(models) != 2 || models[0] != "m" || models[1] != "m" {
		t.Fatalf("requests = %q", models)
	}
	// the next run's rows carry the fields, and nothing is asked again
	for _, e := range rows("s") {
		if e.SemanticMeaning == "" {
			t.Fatalf("a run's rows lack the fields: %+v", e)
		}
	}
	time.Sleep(30 * time.Millisecond)
	if f.trip.hits.Load() != 2 {
		t.Fatalf("asked again: %d", f.trip.hits.Load())
	}
}

func TestSkillSemanticWriterWithoutAModelAsksNothing(t *testing.T) {
	ctx := context.Background()
	f := newSemanticFixture(t)
	catalog := providers.NewCatalog()
	catalog.Set("p", f.models)
	f.kit.catalog = catalog
	if _, err := writeSkillIndex(ctx, f.home, nil); err != nil {
		t.Fatal(err)
	}
	// no override and no published price: no model, no request
	w := newSemanticWriter(ctx, f.home, f.kit, f.store, "", nil)
	skillRowsFor(f.home, f.kit, w)("s")
	time.Sleep(50 * time.Millisecond)
	if f.trip.hits.Load() != 0 {
		t.Fatalf("asked without a model: %d", f.trip.hits.Load())
	}
	if e := f.byName(t, "alpha"); e.SemanticMeaning != "" {
		t.Fatalf("filled without a model: %+v", e)
	}
	// a run starts a drain that finds no model and ends (nothing is asked)
	// an override naming no configured provider is no model either
	w = newSemanticWriter(ctx, f.home, f.kit, f.store, "nope/m", nil)
	skillRowsFor(f.home, f.kit, w)("s")
	time.Sleep(50 * time.Millisecond)
	if f.trip.hits.Load() != 0 {
		t.Fatalf("asked through an unconfigured provider: %d", f.trip.hits.Load())
	}
}
