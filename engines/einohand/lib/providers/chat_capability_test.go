package providers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"zbot/engine/einohand/lib/modelsdev"
)

func TestChatEligibility(t *testing.T) {
	provider := Provider{Type: "openai-compatible", BaseURL: "http://127.0.0.1:11434/v1"}
	cases := []struct {
		name  string
		model CatalogModel
		want  string
	}{
		{"reported completion", CatalogModel{ID: "custom", ChatCapability: ChatModel, ChatCapabilityFingerprint: Fingerprint(provider)}, ChatModel},
		{"reported embedding", CatalogModel{ID: "custom", ChatCapability: NonChatModel, ChatCapabilityFingerprint: Fingerprint(provider)}, NonChatModel},
		{"stale discovery", CatalogModel{ID: "custom", ChatCapability: ChatModel, ChatCapabilityFingerprint: "other"}, UnknownChatModel},
		{"bound specialist", CatalogModel{ID: "guard", ChatCapability: ChatModel, ChatCapabilityFingerprint: Fingerprint(provider), CatalogChatCapability: NonChatModel}, NonChatModel},
		{"decision model", CatalogModel{ID: "nemotron-3.5-decision:latest", ChatCapability: ChatModel, ChatCapabilityFingerprint: Fingerprint(provider)}, NonChatModel},
		{"cached embedding", CatalogModel{ID: "nomic-embed-text:latest"}, NonChatModel},
		{"bound chat", CatalogModel{ID: "assistant", CatalogChatCapability: ChatModel}, ChatModel},
		{"custom unknown", CatalogModel{ID: "custom"}, UnknownChatModel},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.model.ChatEligibility(provider); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}
func TestSnapshotChatCapability(t *testing.T) {
	yes := true
	cases := []struct {
		model modelsdev.Model
		want  string
	}{
		{modelsdev.Model{ID: "reasoner", Reasoning: &yes, Limit: modelsdev.Limit{Output: 4096}}, ChatModel},
		{modelsdev.Model{ID: "plain", Modalities: &modelsdev.Modalities{Input: []string{"text"}, Output: []string{"text"}}}, ChatModel},
		{modelsdev.Model{ID: "image", Modalities: &modelsdev.Modalities{Input: []string{"text"}, Output: []string{"image"}}}, NonChatModel},
		{modelsdev.Model{ID: "guard", Family: "llama-guard", ToolCall: &yes, Limit: modelsdev.Limit{Output: 4096}}, NonChatModel},
		{modelsdev.Model{ID: "unknown"}, ""},
	}
	for _, c := range cases {
		t.Run(c.model.ID, func(t *testing.T) {
			if got := snapshotChatCapability(&c.model); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestDiscoveryChatMetadataIsOptional(t *testing.T) {
	if got := discoveredChatCapability(nil, nil, []byte(`{"input_modalities":["text"],"output_modalities":["image"]}`)); got != NonChatModel {
		t.Fatalf("got %q", got)
	}
	if got := discoveredChatCapability(nil, []byte(`"embedding"`), []byte(`"vendor architecture"`)); got != NonChatModel {
		t.Fatalf("got %q", got)
	}
	if got := discoveredChatCapability([]byte(`{}`), []byte(`[]`), []byte(`"unrelated"`)); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestChatDiscoveryDoesNotStampRoutingFingerprint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte(`{"data":[{"id":"classifier","task":"classification"},{"id":"generator","architecture":{"input_modalities":["text"],"output_modalities":["text"]}}]}`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	provider := Provider{BaseURL: server.URL}
	models, err := NewClient().ListModels(t.Context(), provider, "")
	if err != nil || len(models) != 2 {
		t.Fatalf("discover %v %+v", err, models)
	}
	if models[0].ChatCapability != NonChatModel || models[1].ChatCapability != ChatModel {
		t.Fatalf("capability %+v", models)
	}
	for _, m := range models {
		if m.ProviderFingerprint != "" || m.ChatCapabilityFingerprint != Fingerprint(provider) {
			t.Fatalf("fingerprint %+v", m)
		}
	}
}

func TestPinnedCatalogSpecialists(t *testing.T) {
	index, err := modelsdev.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ vendor, id string }{{"openai", "text-embedding-3-small"}, {"openai", "text-embedding-ada-002"}, {"openrouter", "meta-llama/llama-guard-4-12b"}, {"openrouter", "google/gemini-3.1-flash-image"}, {"openrouter", "openrouter/auto"}} {
		result := index.Lookup(index.Bind(tc.vendor, ""), tc.id, SnapshotFloor)
		if result.Scope != modelsdev.ScopeBound || result.Model == nil || snapshotChatCapability(result.Model) != NonChatModel {
			t.Fatalf("specialist %s/%s not excluded: %+v", tc.vendor, tc.id, result)
		}
	}
}
