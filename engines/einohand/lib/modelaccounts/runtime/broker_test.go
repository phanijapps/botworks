package runtime

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/providers"
)

type testSecrets map[string]string

func (s testSecrets) Set(_ context.Context, k, v string) error { s[k] = v; return nil }
func (s testSecrets) Get(_ context.Context, k string) (string, error) {
	v, ok := s[k]
	if !ok {
		return "", providers.ErrSecretNotFound
	}
	return v, nil
}
func (s testSecrets) Delete(_ context.Context, k string) error { delete(s, k); return nil }

type testNames map[string]bool

func (n testNames) ReserveAccountName(name string) error {
	if _, ok := n[name]; ok {
		return providers.ErrNameExists
	}
	n[name] = false
	return nil
}
func (n testNames) ReleaseAccountName(name string) {
	if !n[name] {
		delete(n, name)
	}
}
func (n testNames) CommitAccountName(name string) { n[name] = true }

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func fixture(t *testing.T, expires time.Time) (*Broker, *modelaccounts.Store, modelaccounts.Registration, config.Paths, testSecrets) {
	t.Helper()
	paths := config.NewPaths(t.TempDir())
	secrets := testSecrets{}
	store, err := modelaccounts.Open(paths, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.HostID(); err != nil {
		t.Fatal(err)
	}
	r, err := store.Register(t.Context(), testNames{}, "chatgpt", "ChatGPT", modelaccounts.VerifiedIdentity{Issuer: authOrigin, Subject: "test", ClientID: "oaiapp_test"}, modelaccounts.Credentials{AccessToken: "old-access", RefreshToken: "old-refresh", IDToken: "verified-id", ExpiresAt: expires, Scopes: []string{"chatgpt.tokens.use.direct"}})
	if err != nil {
		t.Fatal(err)
	}
	return New(store), store, r, paths, secrets
}
func TestConcurrentRenewalAndDisableFence(t *testing.T) {
	b, store, r, _, _ := fixture(t, time.Now().Add(-time.Minute))
	var calls atomic.Int32
	b.http = &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.URL.String() != tokenEndpoint || req.ParseForm() != nil || req.Form.Get("refresh_token") != "old-refresh" || req.Form.Get("client_id") != "oaiapp_test" || req.Form.Has("scope") {
			t.Error("invalid refresh")
		}
		return reply(200, `{"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":3600,"scope":"chatgpt.tokens.use.direct"}`), nil
	})}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, token, release, err := b.Acquire(t.Context(), r.ID, r.AdmissionEpoch, "")
			if err != nil || token != "new-access" {
				t.Error("renewal failed", err)
				return
			}
			release()
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("refresh token rotated more than once")
	}
	current := store.List()[0]
	if current.Generation != r.Generation+1 || current.AdmissionEpoch != r.AdmissionEpoch {
		t.Fatal("refresh changed admission epoch")
	}
	lease, _, release, err := b.Acquire(t.Context(), r.ID, r.AdmissionEpoch, "")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := b.SetEnabled(r.ID, r.Generation, false); err == nil || lease.Err() != nil {
		t.Fatal("stale action fenced a newer lease")
	}
	updated, err := b.SetEnabled(r.ID, current.Generation, false)
	if err != nil || updated.Enabled || lease.Err() == nil || b.Available(r.ID, r.AdmissionEpoch) {
		t.Fatal("disable failed to fence active lease", err)
	}
}
func TestDisconnectDurableBeforeRevokeAndRestart(t *testing.T) {
	b, store, r, paths, secrets := fixture(t, time.Now().Add(time.Hour))
	b.http = &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		current := store.List()[0]
		if current.Enabled || !current.RevocationUnconfirmed || req.URL.String() != revokeEndpoint {
			t.Error("revocation before durable disable")
		}
		return reply(500, `{}`), nil
	})}
	disconnected, err := b.Disconnect(t.Context(), r.ID, r.Generation)
	if err != nil || disconnected.Enabled || !disconnected.RevocationUnconfirmed || disconnected.HasCredentials {
		t.Fatal("disconnect state incorrect", err)
	}
	restored, err := modelaccounts.Open(paths, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if New(restored).Available(r.ID, r.AdmissionEpoch) {
		t.Fatal("restart admitted disconnected account")
	}
	_, store2, r2, paths2, secrets2 := fixture(t, time.Now().Add(time.Hour))
	if _, err := store2.BeginDisconnect(r2.ID, r2.Generation); err != nil {
		t.Fatal(err)
	}
	recovered, err := modelaccounts.Open(paths2, secrets2)
	if err != nil {
		t.Fatal(err)
	}
	if err := recovered.RecoverDisconnects(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := recovered.List()[0]
	if got.Enabled || got.HasCredentials || !got.RevocationUnconfirmed {
		t.Fatal("interrupted disconnect not recovered")
	}
}
func TestCatalogAndQuotaFences(t *testing.T) {
	b, _, r, _, _ := fixture(t, time.Now().Add(time.Hour))
	catalog := providers.NewCatalog()
	b.SetCatalog(catalog)
	p := b.Providers()[0]
	raw, _ := json.Marshal(providers.Model{ID: "model", ProviderFingerprint: providers.Fingerprint(p)})
	var m providers.Model
	if json.Unmarshal(raw, &m) != nil {
		t.Fatal("model")
	}
	if err := b.PublishCatalog(r.ID, r.AdmissionEpoch, func() { catalog.Set(r.Provider, []providers.Model{m}) }); err != nil {
		t.Fatal(err)
	}
	if !b.ModelAllowed(r.ID, r.AdmissionEpoch, "model") {
		t.Fatal("catalog not admitted")
	}
	b.PauseQuota(r.ID, r.AdmissionEpoch)
	if b.Available(r.ID, r.AdmissionEpoch) || !b.Accounts()[0].QuotaPaused {
		t.Fatal("quota was not durable")
	}
	if err := b.PublishCatalog(r.ID, r.AdmissionEpoch, func() { t.Error("stale catalog published") }); err == nil {
		t.Fatal("stale catalog accepted")
	}
}
