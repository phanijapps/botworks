package sysprompt

import (
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
)

func snapWith(prompts map[string]string) registry.Snapshot {
	snap := registry.Snapshot{}
	snap.Prompts = map[string]registry.Prompt{}
	for name, raw := range prompts {
		snap.Prompts[name] = registry.Prompt{Name: name, Raw: raw}
	}
	return snap
}

func TestContextBodies(t *testing.T) {
	if Context(nil, nil) != "" {
		t.Fatal("no hits, no body")
	}
	ctx := Context([]string{"prefers concise answers"}, []string{"ECB — an organization"})
	for _, want := range []string{"Recalled memory:", "prefers concise answers", "Related knowledge:", "ECB"} {
		if !strings.Contains(ctx, want) {
			t.Fatalf("Context lacks %q:\n%s", want, ctx)
		}
	}
	if Context(nil, nil) != "" || strings.Contains(ctx, "## ") {
		t.Fatalf("Context = %q", ctx)
	}
}
