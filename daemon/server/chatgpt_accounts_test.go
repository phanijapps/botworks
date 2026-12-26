package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/providers"
)

func TestChatGPTAccountContractFenced(t *testing.T) {
	s := &Server{}
	h := s.Routes()
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, chatGPTAccountPath, http.StatusOK},
		{http.MethodPost, chatGPTAccountPath + "/authorizations", http.StatusServiceUnavailable},
		{http.MethodGet, chatGPTAccountPath + "/authorizations/attempt-1", http.StatusServiceUnavailable},
		{http.MethodDelete, chatGPTAccountPath + "/authorizations/attempt-1", http.StatusServiceUnavailable},
		{http.MethodPatch, chatGPTAccountPath + "/accounts/account-1", http.StatusServiceUnavailable},
		{http.MethodPost, chatGPTAccountPath + "/accounts/account-1/disconnect", http.StatusServiceUnavailable},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://localhost:8787"+tc.path, strings.NewReader("{}"))
			req.RemoteAddr = "127.0.0.1:50000"
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d cache=%q body=%s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
			}
			if tc.status == http.StatusOK {
				var body apigen.ChatGPTAccountStatus
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Available || body.Reason == nil || *body.Reason != apigen.RuntimeNotReady || body.Accounts == nil || len(body.Accounts) != 0 {
					t.Fatalf("unexpected passive status: %s (%v)", rec.Body.String(), err)
				}
			} else {
				var body apigen.Error
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != "chatgpt_provider_not_ready" {
					t.Fatalf("unexpected unavailable response: %s (%v)", rec.Body.String(), err)
				}
			}
		})
	}
}

func TestChatGPTAccountLocalOperatorBoundary(t *testing.T) {
	s := &Server{}
	h := s.Routes()
	for _, tc := range []struct {
		name, peer, host, origin, forwarded string
		status                              int
	}{
		{name: "LAN peer cannot spoof local Host", peer: "192.0.2.5:50000", host: "localhost:8787", status: 403},
		{name: "rebound Host", peer: "127.0.0.1:50000", host: "remote.example:8787", status: 403},
		{name: "foreign Origin", peer: "127.0.0.1:50000", host: "localhost:8787", origin: "http://remote.example:8787", status: 403},
		{name: "another loopback origin", peer: "127.0.0.1:50000", host: "localhost:8787", origin: "http://localhost:9999", status: 403},
		{name: "proxied request", peer: "127.0.0.1:50000", host: "localhost:8787", forwarded: "192.0.2.5", status: 403},
		{name: "IPv6 loopback", peer: "[::1]:50000", host: "[::1]:8787", origin: "http://[::1]:8787", status: 200},
		{name: "local host", peer: "127.0.0.1:50000", host: "localhost:8787", origin: "http://localhost:8787", status: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+chatGPTAccountPath, nil)
			req.RemoteAddr = tc.peer
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.forwarded != "" {
				req.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d cache=%q body=%s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
			}
		})
	}
	s.SetV1Token("test-operator-token")
	for _, tc := range []struct {
		token  string
		status int
	}{{"", 401}, {"wrong", 401}, {"test-operator-token", 200}} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:8787"+chatGPTAccountPath, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("operator response=%d, want %d", rec.Code, tc.status)
		}
	}
}

func TestChatGPTProvisionalProviderNotPublished(t *testing.T) {
	daemon, st, harness := newTestDaemon(t, func(http.ResponseWriter, *http.Request) {
		t.Error("a fenced provider operation contacted the fake upstream")
	}, nil)
	code, body := mutate(t, http.MethodPost, daemon.URL+"/api/providers", map[string]any{
		"name": "chatgpt-test", "base_url": harness.fake.URL + "/v1", "type": "chatgpt-plan",
		"credential": map[string]any{"kind": "keyring", "key": "unused"},
	})
	if code != http.StatusBadRequest || body["code"] != "invalid_provider" {
		t.Fatalf("generic enrollment status=%d body=%v", code, body)
	}
	if _, err := st.Lookup("chatgpt-test"); err == nil {
		t.Fatal("generic enrollment published an account provider")
	}
	harness.catalog.Set("chatgpt-test", []providers.Model{{ID: "unavailable-model"}})
	code, body = getJSON(t, daemon.URL+"/api/models")
	if code != http.StatusOK || len(body["models"].([]any)) != 0 {
		t.Fatalf("provisional model appeared in catalog: %v", body)
	}
}

func TestChatGPTAccountMutationMediaAndToken(t *testing.T) {
	s := &Server{}
	h := s.Routes()
	for _, media := range []string{"", "application/jsonx", "text/plain", "application/json; invalid"} {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+chatGPTAccountPath+"/authorizations", strings.NewReader("{}"))
		req.RemoteAddr = "127.0.0.1:50000"
		req.Header.Set("Content-Type", media)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("media %q: status=%d cache=%q", media, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	// A configured token must never be treated as absent, even when malformed.
	s.SetV1Token(" ")
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8787"+chatGPTAccountPath, nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("configured token bypass: %d", rec.Code)
	}
}
