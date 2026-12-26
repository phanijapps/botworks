package providers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"zbot/engine/einohand/lib/modelsdev"
)

func TestOllamaReasoningDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"named", `{"thinking":{"values":["low","high","max"]}}`, []string{"low", "high", "max"}},
		{"binary", `{"thinking":{"values":[true,false]}}`, []string{"on", "off"}},
		{"unsupported", `{"thinking":{"values":[false]}}`, nil},
		{"gpt-oss", `{"capabilities":["thinking"],"model_info":{"general.architecture":"gpt-oss"}}`, []string{"low", "medium", "high"}},
		{"glm-5.3:cloud", `{"capabilities":["thinking"]}`, []string{"low", "high", "max"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			p := Provider{Name: "ollama", BaseURL: srv.URL + "/v1"}
			models := NewClient().DiscoverWindows(t.Context(), p, "", []Model{{ID: tc.name}})
			if got := models[0].ReasoningEfforts(p); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			p.BaseURL += "/changed"
			if got := models[0].ReasoningEfforts(p); len(got) != 0 {
				t.Fatalf("stale endpoint controls: %v", got)
			}
		})
	}
}
func TestReasoningRequestAdapters(t *testing.T) {
	for _, tc := range []struct{ host, effort, want string }{
		{"https://api.z.ai/api/paas/v4", "low", `{"reasoning_effort":"low","thinking":{"type":"enabled"}}`},
		{"https://api.z.ai/api/paas/v4", "none", `{"thinking":{"type":"disabled"}}`},
		{"https://openrouter.ai/api/v1", "high", `{"reasoning":{"effort":"high"}}`},
		{"http://localhost:11434/v1", "low", `{"reasoning_effort":"low"}`},
		{"http://localhost:11434/v1", "off", `{"reasoning_effort":"none"}`},
		{"http://localhost:11434/v1", "on", `{"reasoning_effort":"medium"}`},
	} {
		p := Provider{Name: "test", BaseURL: tc.host}
		ctx := WithReasoningEffort(t.Context(), p, "model", tc.effort)
		b, err := json.Marshal(ReasoningFields(ctx, p, "model"))
		if err != nil || string(b) != tc.want {
			t.Fatalf("%s %s: %s (%v)", tc.host, tc.effort, b, err)
		}
		if ReasoningFields(ctx, p, "other") != nil || ReasoningFields(WithReasoningEffort(ctx, p, "model", "default"), p, "model") != nil {
			t.Fatal("choice escaped model or explicit default sent fields")
		}
	}
}

func TestReasoningAcrossChatCompletionModes(t *testing.T) {
	for _, stream := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Effort string `json:"reasoning_effort"`
				Stream bool   `json:"stream"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Effort != "low" || body.Stream != stream {
				t.Errorf("request: %+v, %v", body, err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`))
		}))
		p := Provider{Name: "test", BaseURL: srv.URL}
		ctx := WithReasoningEffort(t.Context(), p, "m", "low")
		client := NewChatClient()
		var err error
		if stream {
			_, err = client.ChatCompletionStream(ctx, p, "m", "", nil, nil, nil)
		} else {
			_, err = client.ChatCompletion(ctx, p, "m", "", nil, nil)
		}
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestBoundToggleControls(t *testing.T) {
	m := applySnapshot(Model{ID: "glm-5.2"}, modelsdev.Result{Scope: modelsdev.ScopeBound, Vendor: "zai-coding-plan", Model: &modelsdev.Model{ReasoningOptions: []modelsdev.Option{{Type: "toggle"}, {Type: "effort", Values: []string{"high", "max"}}}}})
	if got := m.ReasoningEfforts(Provider{BaseURL: "https://api.z.ai/api/paas/v4"}); !reflect.DeepEqual(got, []string{"high", "max", "off"}) {
		t.Fatalf("controls: %v", got)
	}
}
