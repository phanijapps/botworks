package modelsdev

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func sample(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/api.sample.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The trim keeps what the daemon uses and drops the rest; a declared
// false survives it.
func TestDecodeTrimsToTheUsedFields(t *testing.T) {
	doc, err := Decode(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	if v, m := doc.Count(); v != 6 || m != 9 {
		t.Fatalf("vendors, models = %d, %d; want 6, 9", v, m)
	}
	zai := doc.Vendors["zai"]
	if zai == nil || zai.API != "https://api.z.ai/api/paas/v4" {
		t.Fatalf("zai api = %q (trailing slash must go)", zai.API)
	}
	glm := zai.Models["glm-5.3"]
	if glm == nil || glm.Limit != (Limit{Context: 1000000, Output: 131072}) {
		t.Fatalf("zai/glm-5.3 limit = %+v", glm.Limit)
	}
	if !glm.AcceptsEffort("low") || glm.AcceptsEffort("medium") || glm.EffortLevels()[2] != "max" {
		t.Fatalf("zai/glm-5.3 efforts = %v", glm.EffortLevels())
	}
	if glm.ToolCall == nil || !*glm.ToolCall || glm.Reasoning == nil || !*glm.Reasoning {
		t.Fatal("zai/glm-5.3 must carry declared true for tools and reasoning")
	}
	if glm.Family != "glm" || glm.Name != "GLM-5.3" || glm.Cost == nil || glm.Cost.Output != 5.5 || glm.ReleaseDate != "2026-04-25" {
		t.Fatalf("zai/glm-5.3 = %+v", glm)
	}
	emb := doc.Vendors["openai"].Models["text-embedding-3-small"]
	if emb.ToolCall == nil || *emb.ToolCall || emb.Reasoning == nil || *emb.Reasoning {
		t.Fatal("a declared false must survive the trim")
	}
	if emb.Limit.Output != 0 || emb.Limit.Context != 8192 {
		t.Fatalf("embedding limit = %+v", emb.Limit)
	}
	// Nothing the daemon does not use survives: canonical bytes name no dropped field.
	b, err := Canonical(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, dropped := range []string{"description", "npm", `"doc"`, "last_updated", "open_weights", "attachment", "structured_output", "temperature", "knowledge", "dropped by the trim"} {
		if bytes.Contains(b, []byte(dropped)) {
			t.Fatalf("canonical form still carries %q", dropped)
		}
	}
}

// A bad document is refused whole and says why.
func TestDecodeRefusesWhole(t *testing.T) {
	cases := map[string]string{
		"not an object":            `[1,2,3]`,
		"a scalar":                 `"x"`,
		"null":                     `null`,
		"a vendor without models":  `{"a": {"id": "a"}}`,
		"a vendor with model list": `{"a": {"id": "a", "models": []}}`,
		"an empty vendor id":       `{"": {"models": {}}}`,
		"a vendor id mismatch":     `{"a": {"id": "b", "models": {}}}`,
		"a model without id":       `{"a": {"models": {"": {}}}}`,
		"a model id mismatch":      `{"a": {"models": {"x": {"id": "y"}}}}}`,
		"a model that is a list":   `{"a": {"models": {"x": []}}}`,
		"negative context":         `{"a": {"models": {"x": {"limit": {"context": -1}}}}}`,
		"context above the cap":    `{"a": {"models": {"x": {"limit": {"context": 100000001}}}}}`,
		"output above the cap":     `{"a": {"models": {"x": {"limit": {"output": 100000001}}}}}`,
		"a fractional limit":       `{"a": {"models": {"x": {"limit": {"context": 1.5}}}}}`,
	}
	for name, raw := range cases {
		_, err := Decode([]byte(raw))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v; want ErrInvalid", name, err)
		}
	}
	for name, raw := range map[string]string{
		"an empty vendor map is fine": `{}`,
		"a zero limit is unknown":     `{"a": {"models": {"x": {"limit": {"context": 0, "output": 0}}}}}`,
		"a missing limit is unknown":  `{"a": {"models": {"x": {}}}}`,
		"the cap itself is in range":  `{"a": {"models": {"x": {"limit": {"context": 100000000}}}}}`,
	} {
		if _, err := Decode([]byte(raw)); err != nil {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

// The same document always yields the same bytes, and the bytes read
// back as the same document.
func TestCanonicalIsDeterministicAndReadable(t *testing.T) {
	doc, err := Decode(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	first, err := Canonical(doc)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Canonical(doc)
	if err != nil || !bytes.Equal(first, again) {
		t.Fatal("canonical form is not deterministic")
	}
	back, err := ReadCanonical(first)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Canonical(back)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("canonical form does not round-trip")
	}
	// A second decode of the same input lands on identical bytes too.
	fresh, err := Decode(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	third, _ := Canonical(fresh)
	if !bytes.Equal(first, third) {
		t.Fatal("two decodes of one document differ")
	}
}

func TestReadCanonicalRefuses(t *testing.T) {
	for name, raw := range map[string]string{
		"null":                 `null`,
		"no vendors":           `{}`,
		"a vendor null":        `{"vendors": {"a": null}}`,
		"a vendor no models":   `{"vendors": {"a": {"id": "a"}}}`,
		"a model null":         `{"vendors": {"a": {"models": {"x": null}}}}`,
		"a limit out of range": `{"vendors": {"a": {"models": {"x": {"id": "x", "limit": {"context": 200000000}}}}}}`,
	} {
		if _, err := ReadCanonical([]byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v; want ErrInvalid", name, err)
		}
	}
	if _, err := Canonical(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Canonical(nil) = %v", err)
	}
}

// Nothing but the standard library: the design choice this package
// makes has no gate behind it, so this test is its only enforcement.
func TestSnapshotBoundary(t *testing.T) {
	out, err := runGoListDeps(".")
	if err != nil {
		t.Fatal(err)
	}
	if offenders := externalDeps(out, "zbot/engine/einohand/lib/modelsdev"); len(offenders) > 0 {
		t.Fatalf("modelsdev imports outside the standard library: %v", offenders)
	}
}
