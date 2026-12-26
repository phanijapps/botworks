package modelsdev

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

// The pin, as committed on 2026-12-07 from https://models.dev/api.json
// (6,794,601 bytes; the server's ETag is the first 32 hex characters of
// its SHA-256). A re-pin is a reviewed commit: it re-runs
// `task catalog:bundle`, then updates every constant here to what the
// new document says — which is why these are constants and not lookups.
const (
	pinnedGzSHA256   = "7449aff9eeb15324c4a0de14bd6c0ad35927354ec7e796ad271f197db13e91e3"
	pinnedCanonical  = "ed2a663a7e72db715504f8f0efca41d71d11b3dd9a874b2a5d6900a9a1778ef6"
	pinnedRawSHA256  = "8accfd10a18885836023a46e09773cd50dc2ee44afdf5c828ddfd648757e5b33"
	pinnedFetchedAt  = "2026-12-07T16:40:18Z"
	pinnedVendors    = 328
	pinnedModels     = 9915
	pinnedCrossGLM53 = 140 // (vendor, id) matches that answer for glm-5.3 across vendors
)

func embedded(t *testing.T) (gz, rawMeta []byte) {
	t.Helper()
	gz, err := bundleFS.ReadFile("bundle/models.dev.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	rawMeta, err = bundleFS.ReadFile("bundle/meta.json")
	if err != nil {
		t.Fatal(err)
	}
	return gz, rawMeta
}

// The embedded bytes are exactly the pin: the bundle hashes to the
// recorded digest, the provenance says what the commit recorded, and
// the canonical document hashes to what the provenance records.
func TestBundleDigestMatchesMeta(t *testing.T) {
	gz, rawMeta := embedded(t)
	sum := sha256.Sum256(gz)
	if got := hex.EncodeToString(sum[:]); got != pinnedGzSHA256 {
		t.Fatalf("bundle digest %s — not the pin %s (a byte changed, or a re-pin without updating this test)", got, pinnedGzSHA256)
	}
	var meta Meta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.SHA256 != pinnedCanonical || meta.RawSHA256 != pinnedRawSHA256 || meta.FetchedAt != pinnedFetchedAt || meta.Source != "https://models.dev/api.json" || meta.Vendors != pinnedVendors || meta.Models != pinnedModels {
		t.Fatalf("provenance is not the pin's: %+v", meta)
	}
	if _, err := time.Parse(time.RFC3339, meta.FetchedAt); err != nil {
		t.Fatalf("fetched_at is not RFC 3339: %v", err)
	}
	if _, err := ReadBundle(gz, meta); err != nil {
		t.Fatalf("the embedded bundle does not load: %v", err)
	}
	// A flipped byte anywhere in the bundle is refused.
	for _, at := range []int{0, len(gz) / 2, len(gz) - 1} {
		broken := append([]byte{}, gz...)
		broken[at] ^= 0x01
		if _, err := ReadBundle(broken, meta); err == nil {
			t.Fatalf("a bundle with byte %d flipped loaded", at)
		}
	}
}

// The pinned document answers the facts this change was designed on.
func TestIndexAnswersTheMeasuredFacts(t *testing.T) {
	ix, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	if v, m := ix.Len(); v != pinnedVendors || m != pinnedModels {
		t.Fatalf("Len = %d, %d", v, m)
	}
	if _, ok := ix.Vendor("ollama"); ok {
		t.Fatal("ollama is not a catalog vendor — local models come from the provider's own report")
	}
	for _, id := range []string{"glm-5.3", "glm-5.3-flash"} {
		m, ok := ix.Model("zai", id)
		if !ok {
			t.Fatalf("zai/%s absent from the pin", id)
		}
		if m.Limit != (Limit{Context: 1000000, Output: 131072}) || m.ToolCall == nil || !*m.ToolCall || m.Reasoning == nil || !*m.Reasoning {
			t.Fatalf("zai/%s = limit %+v tools %v reasoning %v", id, m.Limit, m.ToolCall, m.Reasoning)
		}
		if levels := m.EffortLevels(); len(levels) != 3 || levels[0] != "low" || levels[1] != "high" || levels[2] != "max" || m.AcceptsEffort("medium") {
			t.Fatalf("zai/%s efforts = %v", id, levels)
		}
	}
	// The operator's endpoint is a vendor of its own.
	if v, ok := ix.Vendor("zai-coding-plan"); !ok || v.API != "https://api.z.ai/api/coding/paas/v4" {
		t.Fatalf("zai-coding-plan = %+v", v)
	}
	// A model the exact-URL vendor does not carry: the host sibling answers.
	if _, ok := ix.Model("zai-coding-plan", "glm-5v-turbo"); ok {
		t.Fatal("zai-coding-plan/glm-5v-turbo is in the pin — update this fact")
	}
	if m, ok := ix.Model("zai", "glm-5v-turbo"); !ok || m.Limit != (Limit{Context: 202752, Output: 131072}) {
		t.Fatalf("zai/glm-5v-turbo = %+v", m)
	}
	if m, ok := ix.Model("zai", "glm-4.5"); !ok || len(m.EffortLevels()) != 0 {
		t.Fatalf("zai/glm-4.5 takes a toggle only: %+v", m.ReasoningOptions)
	}
	if m, ok := ix.Model("openai", "gpt-5.4-pro"); !ok || m.AcceptsEffort("low") || !m.AcceptsEffort("xhigh") {
		t.Fatalf("openai/gpt-5.4-pro efforts = %v", m.EffortLevels())
	}
	// The cross-vendor minimum for a bare id, and how many vendors it
	// spans: the conservative case the chain labels `catalog-min`.
	seen := map[Match]bool{}
	for _, m := range append(append([]Match{}, ix.exact["glm-5.3"]...), ix.bare["glm-5.3"]...) {
		seen[Match{Vendor: m.Vendor, Model: &Model{ID: m.Model.ID}}] = true
	}
	minCtx, withLimit := 0, 0
	for _, group := range [][]Match{ix.exact["glm-5.3"], ix.bare["glm-5.3"]} {
		for _, m := range group {
			if c := m.Model.Limit.Context; c > 0 {
				if minCtx == 0 || c < minCtx {
					minCtx = c
				}
				withLimit++
			}
		}
	}
	if len(seen) != pinnedCrossGLM53 || minCtx != 131072 {
		t.Fatalf("glm-5.3 across vendors: %d matches, min context %d, %d with a limit; want %d matches, min 131072", len(seen), minCtx, withLimit, pinnedCrossGLM53)
	}
	// Loopback is claimed by a vendor: why a local host never binds.
	if v, ok := ix.Vendor("privatemode-ai"); !ok || hostOf(v.API) != "localhost" {
		t.Fatalf("privatemode-ai = %+v", v)
	}
	// 25 vendors declare no api root — the built-in host table's job (2.1).
	apiless := 0
	for _, id := range ix.Vendors() {
		if v, _ := ix.Vendor(id); v.API == "" {
			apiless++
		}
	}
	if apiless != 25 {
		t.Fatalf("api-less vendors = %d; the host table covers 25", apiless)
	}
}

// The pin decodes once and every later call returns the same index.
func TestBundledIsDecodedOnce(t *testing.T) {
	start := time.Now()
	a, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first use (gunzip + verify + decode 3.2 MB): %s", time.Since(start).Round(time.Millisecond))
	b, err := Bundled()
	if err != nil || a != b {
		t.Fatal("Bundled decoded twice")
	}
}
