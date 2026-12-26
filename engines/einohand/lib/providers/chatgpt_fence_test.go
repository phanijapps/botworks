package providers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"zbot/engine/einohand/lib/config"
)

func TestChatGPTProviderAdmissionFence(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		t.Error("reserved account provider reached the upstream")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer upstream.Close()
	for _, candidate := range []Provider{
		{Name: "provisional", Type: config.ProviderTypeChatGPTPlan, BaseURL: upstream.URL, UseKeyring: true},
		{Name: "account-origin", Type: configProviderType, Origin: OriginAccount, BaseURL: upstream.URL, APIKeyEnv: "UNUSED_SECRET"},
	} {
		t.Run(candidate.Name, func(t *testing.T) {
			set := &Set{byName: map[string]Provider{candidate.Name: candidate}, names: []string{candidate.Name}}
			if _, err := set.Lookup(candidate.Name); !errors.Is(err, ErrUnknownProvider) || len(set.List()) != 0 {
				t.Fatalf("provisional provider exposed: %v / %v", err, set.List())
			}
			if candidate.CredentialKind() != CredentialOAuth || CredentialStatusFor(t.Context(), candidate, nil) != CredentialUnavailable {
				t.Fatalf("unexpected provisional credential state")
			}
			if token, err := ResolveCredential(t.Context(), candidate, nil); token != "" || !errors.Is(err, ErrChatGPTProviderNotReady) {
				t.Fatalf("unexpected credential resolution")
			}
			if _, err := NewClient().ListModels(t.Context(), candidate, "unused"); !errors.Is(err, ErrChatGPTProviderNotReady) {
				t.Fatalf("discovery error=%v", err)
			}
			NewClient().DiscoverWindows(t.Context(), candidate, "unused", []Model{{ID: "x"}})
			chat := NewChatClient()
			if _, err := chat.ChatCompletion(t.Context(), candidate, "x", "unused", nil, nil); !errors.Is(err, ErrChatGPTProviderNotReady) {
				t.Fatalf("completion error=%v", err)
			}
			if _, err := chat.ChatCompletionStream(t.Context(), candidate, "x", "unused", nil, nil, nil); !errors.Is(err, ErrChatGPTProviderNotReady) {
				t.Fatalf("stream error=%v", err)
			}
		})
	}
	if requests.Load() != 0 {
		t.Fatal("unexpected outbound requests")
	}
}

func TestChatGPTProviderCannotBeAuthoredOrActivated(t *testing.T) {
	store, secrets, paths := newTestStore(t)
	mustCreate(t, store, "existing", "http://localhost:11434/v1", nil)
	_, err := store.Create(t.Context(), Provider{Name: "blocked", Type: config.ProviderTypeChatGPTPlan, BaseURL: "https://api.openai.com/v1"}, &CredentialInput{Kind: CredentialKeyring, Key: "unused"})
	if !errors.Is(err, ErrChatGPTProviderNotReady) {
		t.Fatalf("create error=%v", err)
	}
	if _, err := secrets.Get(t.Context(), "blocked"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("unexpected credential state: %v", err)
	}

	// The file watcher uses the same strict reload validation as Reload.
	path := filepath.Join(paths.ProvidersDir, "blocked.yaml")
	if err := os.WriteFile(path, []byte("name: blocked\ntype: chatgpt-plan\nbase_url: https://api.openai.com/v1\napi_key: keyring\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Reload(); err == nil {
		t.Fatal("account kind accepted from a managed file")
	}
	if list := store.List(); len(list) != 1 || list[0].Name != "existing" {
		t.Fatalf("last good providers changed: %+v", list)
	}
	if _, err := store.Lookup("blocked"); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("reserved provider lookup error: %v", err)
	}
}

func TestChatGPTHiddenRegistrationReservesProviderName(t *testing.T) {
	s, secrets, paths := newTestStore(t)
	existing := mustCreate(t, s, "existing", "http://localhost:11434/v1", nil)
	// Simulate the later registration store reserving a name before it is
	// admitted. Stop the ordinary file watcher so it cannot replace the
	// deliberately planted snapshot during this test.
	s.Close()
	hidden := Provider{Name: "reserved", Type: config.ProviderTypeChatGPTPlan, Origin: OriginAccount}
	s.mu.Lock()
	s.publish(map[string]Provider{existing.Name: existing, hidden.Name: hidden}, []string{existing.Name, hidden.Name})
	s.mu.Unlock()
	if _, err := s.Lookup(hidden.Name); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("provisional account is visible: %v", err)
	}
	_, err := s.Create(t.Context(), Provider{Name: hidden.Name, Type: configProviderType, BaseURL: "http://localhost:11434/v1"}, &CredentialInput{Kind: CredentialKeyring, Key: "unused"})
	if !errors.Is(err, ErrNameExists) {
		t.Fatalf("create collision: %v", err)
	}
	_, err = s.Update(t.Context(), existing.Name, ProviderPatch{Name: &hidden.Name, Credential: &CredentialInput{Kind: CredentialKeyring, Key: "unused"}})
	if !errors.Is(err, ErrNameExists) {
		t.Fatalf("rename collision: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.ProvidersDir, hidden.Name+".yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reserved file created: %v", err)
	}
	if _, err := secrets.Get(t.Context(), hidden.Name); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("reserved credential written: %v", err)
	}
}
