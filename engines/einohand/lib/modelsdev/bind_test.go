package modelsdev

import (
	"reflect"
	"strings"
	"testing"
)

func mustBundled(t *testing.T) *Index {
	t.Helper()
	ix, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

// A configured provider binds to catalog vendors by its own address:
// exact URL first, then host siblings, then the host table — and a
// local address never binds. An explicit declaration outranks them all;
// one that names no vendor is a warning, not an error.
func TestBindIsProviderQualified(t *testing.T) {
	ix := mustBundled(t)
	cases := []struct {
		name, explicit, base string
		wantVendors          []string
		wantHow              string
		wantWarning          bool
	}{
		{"the operator's coding-plan endpoint", "", "https://api.z.ai/api/coding/paas/v4", []string{"zai-coding-plan", "zai"}, BindExact, false},
		{"a trailing slash is the same endpoint", "", "https://api.z.ai/api/coding/paas/v4/", []string{"zai-coding-plan", "zai"}, BindExact, false},
		{"the standard z.ai endpoint: exact first, the coding-plan sibling after", "", "https://api.z.ai/api/paas/v4", []string{"zai", "zai-coding-plan"}, BindExact, false},
		{"OpenRouter", "", "https://openrouter.ai/api/v1", []string{"openrouter"}, BindExact, false},
		{"the default port is not part of the address", "", "https://openrouter.ai:443/api/v1", []string{"openrouter"}, BindExact, false},
		{"Ollama is unbound — not a vendor, and local anyway", "", "http://localhost:11434/v1", nil, BindUnbound, false},
		{"a local address never binds, even a vendor's own", "", "http://localhost:8080/v1", nil, BindUnbound, false},
		{"a private address never binds", "", "http://192.168.1.20:9000/v1", nil, BindUnbound, false},
		{"an explicit declaration wins over the address", "openrouter", "https://api.z.ai/api/coding/paas/v4", []string{"openrouter"}, BindExplicit, false},
		{"an explicit declaration binds a local address", "zai", "http://localhost:11434/v1", []string{"zai"}, BindExplicit, false},
		{"an unknown declaration warns and matches by address", "nope", "https://openrouter.ai/api/v1", []string{"openrouter"}, BindExact, true},
		{"Bedrock's regional host", "", "https://bedrock-runtime.us-east-1.amazonaws.com/v1", []string{"amazon-bedrock"}, BindTable, false},
		{"Azure OpenAI's per-resource host", "", "https://my-resource.openai.azure.com/openai/deployments", []string{"azure"}, BindTable, false},
		{"Vertex's regional host, both vendors in order", "", "https://us-central1-aiplatform.googleapis.com/v1beta1/projects/p/openai", []string{"google-vertex", "google-vertex-anthropic"}, BindTable, false},
		{"OpenAI", "", "https://api.openai.com/v1", []string{"openai"}, BindTable, false},
		{"a host nobody knows", "", "https://gateway.example.invalid/v1", nil, BindUnbound, false},
		{"not an address", "", "", nil, BindUnbound, false},
	}
	for _, tc := range cases {
		got := ix.Bind(tc.explicit, tc.base)
		if !reflect.DeepEqual(got.Vendors, tc.wantVendors) || got.How != tc.wantHow || (got.Warning != "") != tc.wantWarning {
			t.Errorf("%s: Bind = %+v; want vendors %v how %s warning %v", tc.name, got, tc.wantVendors, tc.wantHow, tc.wantWarning)
		}
	}
	var none *Index
	if b := none.Bind("", "https://openrouter.ai/api/v1"); b.How != BindUnbound || b.Vendors != nil {
		t.Fatalf("a nil index binds nothing: %+v", b)
	}
}

// Every vendor that declares no API root is either in the host table or
// recorded as explicit-only — and nothing in either list is stale. A
// re-pin that adds or removes such a vendor fails here until the lists
// are brought in line.
func TestHostTableCoversEveryApilessVendor(t *testing.T) {
	ix := mustBundled(t)
	named := map[string]bool{}
	for key, ids := range hostTable {
		for _, id := range ids {
			named[id] = true
			v, ok := ix.Vendor(id)
			if !ok {
				t.Errorf("host table %q names vendor %q, which the pin does not hold — remove the entry or re-pin", key, id)
				continue
			}
			if v.API != "" {
				t.Errorf("host table names %q, but the pin gives it an api root (%s) — the exact/host steps cover it; remove the entry", id, v.API)
			}
		}
	}
	for id, why := range apiLessUnbound {
		if why == "" {
			t.Errorf("apiLessUnbound[%q] needs its reason", id)
		}
		if named[id] {
			t.Errorf("vendor %q is in both the host table and the explicit-only list", id)
		}
		if v, ok := ix.Vendor(id); !ok || v.API != "" {
			t.Errorf("explicit-only %q is not an api-less vendor in the pin — remove it or re-pin", id)
		}
		named[id] = true
	}
	var missing []string
	for _, id := range ix.Vendors() {
		if v, _ := ix.Vendor(id); v.API == "" && !named[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("api-less vendors the pin holds and neither list names: %s (add a host you can vouch for, or record the vendor as explicit-only with its reason)", strings.Join(missing, ", "))
	}
}

func TestNormURLAndHosts(t *testing.T) {
	for in, want := range map[string]string{
		"https://API.Z.ai:443/api/coding/paas/v4/": "https://api.z.ai/api/coding/paas/v4",
		"http://localhost:11434/v1":                "http://localhost:11434/v1",
		"http://Host:80/":                          "http://host",
		"api.openai.com/v1":                        "https://api.openai.com/v1",
		"":                                         "",
		":::not a url":                             "",
	} {
		if got := normURL(in); got != want {
			t.Errorf("normURL(%q) = %q; want %q", in, got, want)
		}
	}
	for host, want := range map[string]bool{"localhost": true, "LOCALHOST": true, "a.localhost": true, "127.0.0.1": true, "::1": true, "10.1.2.3": true, "192.168.0.5": true, "169.254.1.1": true, "printer.local": true, "api.z.ai": false, "8.8.8.8": false, "": false} {
		if got := isLocalHost(host); got != want {
			t.Errorf("isLocalHost(%q) = %v; want %v", host, got, want)
		}
	}
	if hostOf("https://api.z.ai:8443/x") != "api.z.ai" || hostOf("api.z.ai") != "api.z.ai" || hostOf("") != "" {
		t.Fatal("hostOf")
	}
}
