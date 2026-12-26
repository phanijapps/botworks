package modelsdev

import (
	"reflect"
	"testing"
)

const runFloor = 72_000 // MinInputTokens + DefaultReserveTokens, as the caller passes it

func bind(t *testing.T, explicit, base string) Binding {
	t.Helper()
	return mustBundled(t).Bind(explicit, base)
}

func unbound(t *testing.T) Binding { return bind(t, "", "http://localhost:11434/v1") }

// Inside the binding a model is the vendor's own entry — by exact key,
// through a host sibling, or with one tag removed. A cross match never
// claims bound scope and never carries tool support.
func TestLookupNeverPromotesCrossToBound(t *testing.T) {
	ix := mustBundled(t)
	codingPlan := bind(t, "", "https://api.z.ai/api/coding/paas/v4")
	if r := ix.Lookup(codingPlan, "glm-5.3", runFloor); r.Scope != ScopeBound || r.Vendor != "zai-coding-plan" || r.Context != 1000000 || r.Output != 131072 || r.Tag {
		t.Fatalf("coding plan glm-5.3 = %+v", r)
	} else if known, supported := r.Tools(); !known || !supported {
		t.Fatal("a bound match declares tool support")
	} else if levels := r.EffortLevels(); !reflect.DeepEqual(levels, []string{"low", "high", "max"}) {
		t.Fatalf("bound efforts = %v", levels)
	}
	// Absent from the exact-URL vendor: the host sibling answers.
	if r := ix.Lookup(codingPlan, "glm-5v-turbo", runFloor); r.Scope != ScopeBound || r.Vendor != "zai" || r.Context != 202752 {
		t.Fatalf("glm-5v-turbo = %+v", r)
	}
	// One tag removed inside the binding.
	if r := ix.Lookup(bind(t, "", "https://openrouter.ai/api/v1"), "openai/gpt-6.2-astra:batch", runFloor); r.Scope != ScopeBound || r.Vendor != "openrouter" || !r.Tag {
		t.Fatalf("openrouter openai/gpt-6.2-astra:batch = %+v", r)
	}
	// An explicit binding is a binding.
	if r := ix.Lookup(bind(t, "openrouter", "http://localhost:11434/v1"), "z-ai/glm-5.3", runFloor); r.Scope != ScopeBound || r.Vendor != "openrouter" || r.Context != 1048576 {
		t.Fatalf("explicit openrouter z-ai/glm-5.3 = %+v", r)
	}
	// The floor is a cross rule: a bound model may declare less than it.
	if r := ix.Lookup(bind(t, "zai", ""), "glm-4.5v", runFloor); r.Scope != ScopeBound || r.Context != 64000 {
		t.Fatalf("bound glm-4.5v = %+v", r)
	}

	none := unbound(t)
	// Cross: the smallest anyone publishes, tools unknown, counted.
	r := ix.Lookup(none, "glm-5.3", runFloor)
	if r.Scope != ScopeCross || r.Vendor != "" || r.Model != nil || r.Context != 131072 || r.Output != 16384 || r.Matches != pinnedCrossGLM53 || r.Tag {
		t.Fatalf("cross glm-5.3 = %+v", r)
	}
	if known, _ := r.Tools(); known {
		t.Fatal("a cross match must not declare tool support")
	}
	if r.EffortLevels() != nil {
		t.Fatal("a cross match must not declare effort levels")
	}
	// Cross through a tag and through a vendor prefix — the same answer.
	for _, id := range []string{"glm-5.3:cloud", "z-ai/glm-5.3", "some-vendor/glm-5.3:latest"} {
		if r := ix.Lookup(none, id, runFloor); r.Scope != ScopeCross || r.Context != 131072 || r.Matches != pinnedCrossGLM53 {
			t.Fatalf("cross %s = %+v", id, r)
		}
	}
	// Nobody publishes an Ollama tag's family name.
	if r := ix.Lookup(none, "llama3.1:8b", runFloor); r.Scope != ScopeUnknown {
		t.Fatalf("llama3.1:8b = %+v", r)
	}
	if r := ix.Lookup(none, "", runFloor); r.Scope != ScopeUnknown {
		t.Fatalf("empty id = %+v", r)
	}
	var nilIndex *Index
	if r := nilIndex.Lookup(codingPlan, "glm-5.3", runFloor); r.Scope != ScopeUnknown {
		t.Fatalf("nil index = %+v", r)
	}
}

// A cross minimum too small to run is not a limit: the match is
// unknown, and says why.
func TestCrossMinimumBelowTheFloorIsUnknown(t *testing.T) {
	ix := mustBundled(t)
	none := unbound(t)
	// nomic-embed-text is published once, at 8,192.
	if r := ix.Lookup(none, "nomic-embed-text", runFloor); r.Scope != ScopeUnknown || r.Note == "" {
		t.Fatalf("with the floor = %+v", r)
	}
	if r := ix.Lookup(none, "nomic-embed-text", 0); r.Scope != ScopeCross || r.Context != 8192 {
		t.Fatalf("without a floor = %+v", r)
	}
	// glm-4.5v: 64,000 at z.ai and smaller elsewhere — cross is refused, bound is not.
	if r := ix.Lookup(none, "glm-4.5v", runFloor); r.Scope != ScopeUnknown || r.Matches == 0 {
		t.Fatalf("cross glm-4.5v = %+v", r)
	}
	if r := ix.Lookup(bind(t, "zai", ""), "glm-4.5v", runFloor); r.Scope != ScopeBound || r.Context != 64000 {
		t.Fatalf("bound glm-4.5v = %+v", r)
	}
	// A floor that the minimum clears leaves the cross match standing.
	if r := ix.Lookup(none, "glm-5.3", runFloor); r.Scope != ScopeCross || r.Note != "" {
		t.Fatalf("glm-5.3 with the floor = %+v", r)
	}
}
