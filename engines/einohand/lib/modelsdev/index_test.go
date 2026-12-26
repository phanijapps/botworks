package modelsdev

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// The index arranges a document once, in a stable order: the same
// document always answers the same way.
func TestIndexIsOrderedAndComplete(t *testing.T) {
	doc, err := Decode(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndex(doc, Meta{Source: "https://models.dev/api.json"})
	if v, m := ix.Len(); v != 6 || m != 9 {
		t.Fatalf("Len = %d, %d; want 6, 9", v, m)
	}
	if got := ix.Meta(); got.Vendors != 6 || got.Models != 9 || got.Source != "https://models.dev/api.json" {
		t.Fatalf("meta counts were not filled from the document: %+v", got)
	}
	want := []string{"empty", "openai", "openrouter", "privatemode-ai", "zai", "zai-coding-plan"}
	if got := ix.Vendors(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Vendors = %v", got)
	}
	// Exact keys: both z.ai vendors publish glm-5.3, in vendor order.
	var exact []string
	for _, m := range ix.exact["glm-5.3"] {
		exact = append(exact, m.Vendor)
	}
	if want := []string{"zai", "zai-coding-plan"}; !reflect.DeepEqual(exact, want) {
		t.Fatalf("exact glm-5.3 = %v", exact)
	}
	// Bare names: OpenRouter's vendor-prefixed key answers for glm-5.3 too.
	var bare []string
	for _, m := range ix.bare["glm-5.3"] {
		bare = append(bare, m.Vendor+"/"+m.Model.ID)
	}
	if want := []string{"openrouter/z-ai/glm-5.3"}; !reflect.DeepEqual(bare, want) {
		t.Fatalf("bare glm-5.3 = %v", bare)
	}
	if _, ok := ix.bare["gpt-5.4-pro"]; ok {
		t.Fatal("a key without a vendor prefix must not land in the bare index")
	}
	m, ok := ix.Model("zai", "glm-5.3")
	if !ok || m.Limit.Output != 131072 {
		t.Fatalf("Model(zai, glm-5.3) = %+v, %v", m, ok)
	}
	if _, ok := ix.Model("zai", "GLM-5.3"); ok {
		t.Fatal("Model is exact: case matters for the vendor's own key")
	}
	if _, ok := ix.Model("nope", "glm-5.3"); ok {
		t.Fatal("an unknown vendor must not answer")
	}
}

// A nil index is "no snapshot": safe to call, answers nothing.
func TestNilIndexAnswersNothing(t *testing.T) {
	var ix *Index
	if !ix.Nil() || ix.Vendors() == nil || len(ix.Vendors()) != 0 {
		t.Fatal("a nil index must be empty, not panicking")
	}
	if v, m := ix.Len(); v != 0 || m != 0 {
		t.Fatalf("Len on nil = %d, %d", v, m)
	}
	if _, ok := ix.Model("zai", "glm-5.3"); ok {
		t.Fatal("a nil index must not answer Model")
	}
	if ix.Meta().Source != "" {
		t.Fatal("a nil index has no provenance")
	}
}

// One trailing tag is removed — never more, never the whole id.
func TestStripTag(t *testing.T) {
	for in, want := range map[string]string{
		"openai/gpt-6.2-astra:batch":  "openai/gpt-6.2-astra",
		"qwen3.5:397b-cloud":          "qwen3.5",
		"hf.co/user/repo-GGUF:IQ4_XS": "hf.co/user/repo-GGUF",
		"glm-5.3":                     "glm-5.3",
		":leading":                    ":leading",
		"has:two:tags":                "has:two",
		"openrouter/openai/gpt-6.2-astra:batch:variant": "openrouter/openai/gpt-6.2-astra:batch",
	} {
		if got := stripTag(in); got != want {
			t.Errorf("stripTag(%q) = %q; want %q", in, got, want)
		}
	}
}

// runGoListDeps lists a package's dependencies the way the gates do.
func runGoListDeps(pkg string) ([]string, error) {
	cmd := exec.Command("go", "list", "-deps", pkg)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// externalDeps names every dependency outside the standard library and
// outside the package itself.
func externalDeps(deps []string, self string) []string {
	var offenders []string
	for _, dep := range deps {
		if dep == "." || dep == self {
			continue
		}
		if strings.HasPrefix(dep, "zbot/") {
			offenders = append(offenders, dep)
			continue
		}
		first := dep
		if i := strings.IndexByte(dep, '/'); i >= 0 {
			first = dep[:i]
		}
		if strings.Contains(first, ".") {
			offenders = append(offenders, dep)
		}
	}
	return offenders
}
