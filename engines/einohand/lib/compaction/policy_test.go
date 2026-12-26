package compaction

import (
	"fmt"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/config"
)

type recordingPolicy struct {
	calls []Request
}

func (p *recordingPolicy) Check(r Request) error {
	p.calls = append(p.calls, r)
	return nil
}

// TestInputGuardIsCheckRequest (37): the input guard behind the seam is
// the guard that was — the same answer for a known limit, none for an
// unknown one.
func TestInputGuardIsCheckRequest(t *testing.T) {
	var g InputGuard
	for _, tc := range []struct{ limit, bytes int }{{0, 1 << 20}, {1000, 100}, {1000, 4000}} {
		want := CheckRequest("m", tc.limit, tc.bytes)
		got := g.Check(Request{Model: "m", Limit: tc.limit, Bytes: tc.bytes})
		if (want == nil) != (got == nil) || fmt.Sprint(want) != fmt.Sprint(got) {
			t.Fatalf("limit %d bytes %d: guard %v, CheckRequest %v", tc.limit, tc.bytes, got, want)
		}
	}
}

// TestPoliciesRouteAModel (37): a model mapped to a policy gets it — by
// its qualified name — and every other model the default; a nil registry
// is the default too. The request reaches the policy as measured.
func TestPoliciesRouteAModel(t *testing.T) {
	fake := &recordingPolicy{}
	p := NewPolicies(InputGuard{})
	p.Set("zai/glm-5.3", fake)
	if p.For("zai", "glm-5.3") != ContextPolicy(fake) {
		t.Fatal("a mapped model did not get its policy")
	}
	if _, ok := p.For("zai", "glm-5.2").(InputGuard); !ok {
		t.Fatal("an unmapped model did not get the default")
	}
	if _, ok := p.For("ollama", "glm-5.3").(InputGuard); !ok {
		t.Fatal("the mapping ignored the provider")
	}
	var none *Policies
	if _, ok := none.For("zai", "glm-5.3").(One); !ok { // the default since 39
		t.Fatal("a nil registry is not the standard policy")
	}
	_ = p.For("zai", "glm-5.3").Check(Request{Model: "glm-5.3", Limit: 7, Bytes: 9})
	if len(fake.calls) != 1 || fake.calls[0] != (Request{Model: "glm-5.3", Limit: 7, Bytes: 9}) {
		t.Fatalf("the policy saw %+v", fake.calls)
	}
}

// TestPoliciesFromConfig (37): `compaction.freehand_models`
// names a policy per model; a name that is no policy yet is said once and
// the default applies — the owner's later policies join `KnownPolicies`.
func TestPoliciesFromConfig(t *testing.T) {
	fake := &recordingPolicy{}
	known := KnownPolicies()
	if _, ok := known["input-guard"].(InputGuard); !ok {
		t.Fatalf("the known policies: %+v", known)
	}
	if _, ok := known["clear"].(One); !ok { // 39: the default
		t.Fatalf("the known policies: %+v", known)
	}
	known["loose"] = fake
	var notes []string
	logf := func(format string, args ...any) { notes = append(notes, fmt.Sprintf(format, args...)) }
	p := PoliciesFromConfig(config.CompactionConfig{FreehandModels: map[string]string{"zai/glm-5.3": "loose", "ollama/qwen3:32b": "no-such"}}, known, logf)
	if p.For("zai", "glm-5.3") != ContextPolicy(fake) {
		t.Fatal("a configured model did not get its policy")
	}
	if _, ok := p.For("ollama", "qwen3:32b").(One); !ok { // the default since 39: the guard and the clearing
		t.Fatal("an unknown policy name did not fall back to the default")
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "ollama/qwen3:32b") || !strings.Contains(notes[0], "no-such") || !strings.Contains(notes[0], "compaction.freehand_models") {
		t.Fatalf("notes = %q", notes)
	}
	// nothing configured: the default everywhere, nothing said
	notes = nil
	p = PoliciesFromConfig(config.CompactionConfig{}, known, logf)
	if _, ok := p.For("zai", "glm-5.3").(One); !ok || len(notes) != 0 {
		t.Fatalf("empty config: %+v notes = %q", p.For("zai", "glm-5.3"), notes)
	}
	// a nil under a name is no policy (said, the default applies); a nil logf is no panic
	nilKnown := KnownPolicies()
	nilKnown["loose"] = nil
	notes = nil
	p = PoliciesFromConfig(config.CompactionConfig{FreehandModels: map[string]string{"zai/glm-5.3": "loose"}}, nilKnown, logf)
	if _, ok := p.For("zai", "glm-5.3").(One); !ok || len(notes) != 1 {
		t.Fatalf("a nil policy: %T notes = %q", p.For("zai", "glm-5.3"), notes)
	}
	if p = PoliciesFromConfig(config.CompactionConfig{FreehandModels: map[string]string{"zai/glm-5.3": "loose"}}, nilKnown, nil); p == nil {
		t.Fatal("a nil logf")
	}
}
