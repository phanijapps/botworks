package boot

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"zbot/shard/engine/config"
	"zbot/shard/engine/modelsdev"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
)

// An agent's reasoning_effort the pinned model does not list is a load
// warning naming agent, model and the accepted levels — the agent still
// loads and the value is still sent. Nothing known is nothing said.
func TestAgentEffortNotListedWarns(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	catalog.SetEnrich(store.Enrich())
	levels := analysisEffortLevels(catalog)

	// The seam answers only for a bound match.
	if got := levels("zai", "glm-5.3"); !reflect.DeepEqual(got, []string{"low", "high", "max"}) {
		t.Fatalf("zai/glm-5.3 levels = %v", got)
	}
	if got := levels("ollama", "glm-5.3:cloud"); got != nil {
		t.Fatalf("an unbound provider has no levels to declare: %v", got)
	}
	if got := levels("zai", "glm-4.5"); got != nil {
		t.Fatalf("a toggle-only model declares no levels: %v", got)
	}

	agents := map[string]registry.AgentSpec{
		"builder":  {Name: "builder", Model: "zai/glm-5.3", ReasoningEffort: "medium"},      // not listed
		"planner":  {Name: "planner", Model: "zai/glm-5.3", ReasoningEffort: "low"},         // listed
		"typist":   {Name: "typist", Model: "zai/glm-5.3"},                                  // no effort declared
		"free":     {Name: "free", ReasoningEffort: "medium"},                               // no pin
		"local":    {Name: "local", Model: "ollama/llama3.1:8b", ReasoningEffort: "medium"}, // unknown model
		"reviewer": {Name: "reviewer", Model: "zai/glm-5.3", ReasoningEffort: "high"},       // listed
	}
	warnings := agentEffortWarnings(agents, levels)
	if len(warnings) != 1 {
		t.Fatalf("warnings = %q", warnings)
	}
	w := warnings[0]
	for _, want := range []string{"agent builder", `"medium"`, "zai/glm-5.3", "low, high, max", "sent as declared"} {
		if !strings.Contains(w, want) {
			t.Fatalf("warning %q lacks %q", w, want)
		}
	}
	if agentEffortWarnings(agents, nil) != nil || agentEffortWarnings(nil, levels) != nil {
		t.Fatal("no seam or no agents: no warnings")
	}
}

// Each warning is reported once until it is resolved and comes back.
func TestEffortReporterReportsEachWarningOnce(t *testing.T) {
	levels := func(_, _ string) []string { return []string{"low", "high", "max"} }
	var logged []string
	report := effortReporter(levels, func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) })
	bad := map[string]registry.AgentSpec{"builder": {Name: "builder", Model: "zai/glm-5.3", ReasoningEffort: "medium"}}
	fixed := map[string]registry.AgentSpec{"builder": {Name: "builder", Model: "zai/glm-5.3", ReasoningEffort: "low"}}
	report(bad)
	report(bad)
	if len(logged) != 1 {
		t.Fatalf("the same warning must be reported once: %q", logged)
	}
	report(fixed)
	if len(logged) != 1 {
		t.Fatalf("a resolved warning is silent: %q", logged)
	}
	report(bad)
	if len(logged) != 2 {
		t.Fatalf("a warning that comes back is reported again: %q", logged)
	}
}

// E2: the output limit the analyst asks for is the bound vendor's
// declaration — never a cross-vendor minimum.
func TestAnalysisOutputLimitIsBoundOnly(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/coding/paas/v4"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	catalog.SetEnrich(store.Enrich())
	out := analysisOutputLimit(catalog)
	for _, tc := range []struct {
		provider, model string
		want            int
	}{
		{"zai", "glm-5.3", 131072},      // the exact-URL vendor
		{"zai", "glm-5v-turbo", 131072}, // the host sibling
		{"ollama", "glm-5.3:cloud", 0},  // cross: not used
		{"zai", "mystery", 0},           // unknown
		{"nowhere", "glm-5.3", 0},       // not a configured provider
	} {
		if got := out(tc.provider, tc.model); got != tc.want {
			t.Errorf("%s/%s output limit = %d; want %d", tc.provider, tc.model, got, tc.want)
		}
	}
}
