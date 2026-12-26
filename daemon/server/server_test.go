package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/skills"
)

// newTestDaemon builds the daemon over a temp home (config.yaml entries +
// managed provider files) and an in-process fake provider endpoint. Unit
// tests never leave the machine.
func newTestDaemon(t *testing.T, providerHandler http.HandlerFunc, cfgProviders []config.ProviderConfig) (*httptest.Server, *providers.Store, *fakeSecretsHarness) {
	t.Helper()
	fake := httptest.NewServer(providerHandler)
	t.Cleanup(fake.Close)

	if cfgProviders == nil {
		cfgProviders = []config.ProviderConfig{
			{Name: "ollama", Type: "openai-compatible", BaseURL: fake.URL + "/v1"},
			{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/v1", APIKeyEnv: "ZAI_API_KEY"},
		}
	}
	home := t.TempDir()
	paths := config.NewPaths(home)
	if err := config.Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Server.Address = "127.0.0.1:0"
	cfg.Providers = cfgProviders
	secrets := newFakeSecrets()
	store, err := providers.NewStore(paths, cfg, secrets)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	daemon := httptest.NewServer(New(store, providers.NewClient(), catalog, newFakeChatService(), nil, nil, nil, nil, nil, nil, nil, "test").Routes())
	t.Cleanup(daemon.Close)
	return daemon, store, &fakeSecretsHarness{fake: fake, secrets: secrets, paths: paths, catalog: catalog}
}

type fakeSecretsHarness struct {
	fake    *httptest.Server
	secrets *fakeSecrets
	paths   config.Paths
	catalog *providers.Catalog
}

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, body
}

func TestGetHealth(t *testing.T) {
	daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
	code, body := getJSON(t, daemon.URL+"/healthz")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if body["service"] != "zbotd" || body["status"] != "ok" || body["version"] != "test" {
		t.Fatalf("unexpected health body: %v", body)
	}
}

// /healthz carries memory.embeddings when a provider is installed and
// omits it otherwise (memory-recall-embeddings D-E1) — an older daemon's
// shape stays valid.
func TestGetHealthMemoryStatus(t *testing.T) {
	s := &Server{version: "test"}
	code, body := getJSON(t, healthURL(t, s))
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if _, present := body["memory"]; present {
		t.Fatalf("without a provider the field is omitted: %v", body)
	}
	s.SetMemoryStatus(func() MemoryStatus {
		return MemoryStatus{Producer: "on", Model: "BAAI/bge-small-en-v1.5", Pending: 7}
	})
	_, body = getJSON(t, healthURL(t, s))
	mem, _ := body["memory"].(map[string]any)
	emb, _ := mem["embeddings"].(map[string]any)
	if emb["producer"] != "on" || emb["reason"] != "" || emb["model"] != "BAAI/bge-small-en-v1.5" || emb["pending"] != float64(7) {
		t.Fatalf("memory.embeddings = %v", body)
	}
	s.SetMemoryStatus(func() MemoryStatus {
		return MemoryStatus{Producer: "off", Reason: "cold_cache", Model: "BAAI/bge-small-en-v1.5", Pending: 1049}
	})
	_, body = getJSON(t, healthURL(t, s))
	emb, _ = body["memory"].(map[string]any)["embeddings"].(map[string]any)
	if emb["producer"] != "off" || emb["reason"] != "cold_cache" || emb["pending"] != float64(1049) {
		t.Fatalf("memory.embeddings = %v", body)
	}
}

func healthURL(t *testing.T, s *Server) string {
	t.Helper()
	srv := httptest.NewServer(s.Routes())
	t.Cleanup(srv.Close)
	return srv.URL + "/healthz"
}

func TestListProviders(t *testing.T) {
	t.Run("origins, credential status, and no secrets", func(t *testing.T) {
		t.Setenv("ZAI_API_KEY", "super-secret-value")
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
		code, body := getJSON(t, daemon.URL+"/api/providers")
		if code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		list := body["providers"].([]any)
		if len(list) != 2 {
			t.Fatalf("want 2 providers, got: %v", body)
		}
		first := list[0].(map[string]any)
		if first["origin"] != "config" || first["credential_status"] != "unset" || first["credential"] != "none" {
			t.Fatalf("unexpected config-origin provider: %v", first)
		}
		second := list[1].(map[string]any)
		if second["credential"] != "env" || second["credential_status"] != "ready" || second["credential_configured"] != true {
			t.Fatalf("unexpected env credential status: %v", second)
		}
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "super-secret-value") {
			t.Fatal("credential value leaked in provider list")
		}
	})

	t.Run("empty list when nothing configured", func(t *testing.T) {
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, []config.ProviderConfig{})
		code, body := getJSON(t, daemon.URL+"/api/providers")
		if code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		if list := body["providers"].([]any); len(list) != 0 {
			t.Fatalf("want empty list, got: %v", body)
		}
	})
}

func TestListProviderModels(t *testing.T) {
	t.Run("success proxies discovered models", func(t *testing.T) {
		// A non-Ollama provider: the model list answers; the window
		// probe (/api/version) is a 404 and nothing else is asked.
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/models":
				_, _ = fmt.Fprint(w, `{"object":"list","data":[{"id":"glm-5.3"},{"id":"qwen:7b"}]}`)
			case "/api/version":
				w.WriteHeader(http.StatusNotFound)
			default:
				t.Errorf("unexpected provider path %q", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}, nil)
		code, body := getJSON(t, daemon.URL+"/api/providers/ollama/models")
		if code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		models := body["models"].([]any)
		if len(models) != 2 || models[0].(map[string]any)["id"] != "glm-5.3" {
			t.Fatalf("unexpected models: %v", body)
		}
	})

	t.Run("an Ollama provider reports context windows", func(t *testing.T) {
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/models":
				_, _ = fmt.Fprint(w, `{"object":"list","data":[{"id":"glm5:latest"},{"id":"qwen3:32b"}]}`)
			case "/api/version":
				_, _ = fmt.Fprint(w, `{"version":"0.34.2"}`)
			case "/api/show":
				var body struct{ Model string }
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body.Model == "glm5:latest" {
					_, _ = fmt.Fprint(w, `{"model_info":{"general.architecture":"glm5_next","glm5_next.context_length":1048576}}`)
				} else {
					w.WriteHeader(http.StatusNotFound)
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}, nil)
		code, body := getJSON(t, daemon.URL+"/api/providers/ollama/models")
		if code != http.StatusOK {
			t.Fatalf("status = %d, want 200", code)
		}
		models := body["models"].([]any)
		if models[0].(map[string]any)["context_window"] != float64(1048576) {
			t.Fatalf("discovered window missing: %v", models[0])
		}
		if _, has := models[1].(map[string]any)["context_window"]; has {
			t.Fatalf("a model /api/show does not know carries no window: %v", models[1])
		}
	})

	t.Run("unknown provider is typed 404", func(t *testing.T) {
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
		code, body := getJSON(t, daemon.URL+"/api/providers/nope/models")
		if code != http.StatusNotFound || body["code"] != "not_found" {
			t.Fatalf("want typed 404, got: %d %v", code, body)
		}
	})

	t.Run("provider auth failure is typed 502 unauthorized", func(t *testing.T) {
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}, nil)
		code, body := getJSON(t, daemon.URL+"/api/providers/ollama/models")
		if code != http.StatusBadGateway || body["reason"] != "unauthorized" {
			t.Fatalf("want typed unauthorized, got: %d %v", code, body)
		}
	})

	t.Run("unreachable provider is typed 502 unreachable", func(t *testing.T) {
		var fakeURL string
		fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		fakeURL = fake.URL
		fake.Close() // nothing listens: the provider is down
		cfg := []config.ProviderConfig{{Name: "down", Type: "openai-compatible", BaseURL: fakeURL + "/v1"}}
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, cfg)
		code, body := getJSON(t, daemon.URL+"/api/providers/down/models")
		if code != http.StatusBadGateway || body["reason"] != "unreachable" {
			t.Fatalf("want typed unreachable, got: %d %v", code, body)
		}
	})

	t.Run("malformed provider body is typed 502 malformed", func(t *testing.T) {
		daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprint(w, `<html>not json</html>`)
		}, nil)
		code, body := getJSON(t, daemon.URL+"/api/providers/ollama/models")
		if code != http.StatusBadGateway || body["reason"] != "malformed" {
			t.Fatalf("want typed malformed, got: %d %v", code, body)
		}
	})
}

func TestUnimplementedContractOperations(t *testing.T) {
	// The contract is ahead of implementation: goal/session operations
	// stay on the generated 501 stubs (bare status, no body) until their
	// owning change lands.
	daemon, _, _ := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
	// Sessions are now implemented (list returns 200); goals is implemented
	// too. Only resume remains 501.
	resp, err := http.Post(daemon.URL+"/api/sessions/x/resume", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("resume = %d, want 501", resp.StatusCode)
	}
}

// newFakeChatService gives handler tests an empty transcript service.
func newFakeChatService() ChatService { return &stubChatService{} }

type stubChatService struct{}

func (s *stubChatService) SendIn(ctx context.Context, sessionID, text, providerName, model string, opts ...chat.SendOption) chat.SendOutcome {
	return chat.SendOutcome{Err: fmt.Errorf("stub")}
}
func (s *stubChatService) SendStreamIn(ctx context.Context, sessionID, text, providerName, model string, onDelta func(chat.Delta), opts ...chat.SendOption) chat.SendOutcome {
	return s.SendIn(ctx, sessionID, text, providerName, model, opts...)
}
func (s *stubChatService) PreparePick(ctx context.Context, sessionID, text, name, hash string) (*skills.PreparedPick, error) {
	return nil, &chat.SkillRefusal{Reason: "skill_pick: no picker in this stub"}
}
func (s *stubChatService) SyncIn(sessionID string, afterSeq int64, limit int) ([]zbotstore.Message, int64, bool, error) {
	return nil, afterSeq, false, nil
}
func (s *stubChatService) TailIn(sessionID string, beforeSeq int64, limit int) ([]zbotstore.Message, int64, bool, error) {
	return nil, 0, false, nil
}
func (s *stubChatService) AdmitStream(ctx context.Context, _ string) (context.Context, func(), error) {
	return ctx, func() {}, nil
}

func (s *stubChatService) TrySessionLease(string) (func(), bool) { return func() {}, true }
