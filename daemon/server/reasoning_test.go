package server

import (
	"net/http/httptest"
	"os"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

func TestReasoningAdmission(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}}, newFakeSecrets())
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("ollama")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	catalog.Set("ollama", []providers.Model{{ID: "m", ProviderFingerprint: providers.Fingerprint(p), ThinkingKnown: true, ThinkingEfforts: []string{"low", "high"}}})
	s := New(ps, providers.NewClient(), catalog, nil, nil, nil, nil, nil, nil, nil, nil, "test")
	for _, tc := range []struct {
		level string
		ok    bool
	}{
		{"low", true}, {"default", true}, {"medium", false}, {"", false},
	} {
		w := httptest.NewRecorder()
		ctx, ok := s.admitReasoning(w, t.Context(), "ollama", "m", &tc.level)
		if ok != tc.ok {
			t.Fatalf("%s accepted=%v; %s", tc.level, ok, w.Body.String())
		}
		if ok && !providers.HasReasoningOverride(ctx, p, "m") {
			t.Fatal("choice missing")
		}
		if !ok && w.Code != 400 {
			t.Fatalf("status %d", w.Code)
		}
	}
}
