//go:build unix

package connectorworker

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
	"zbot/engine/einohand/lib/providers"
)

type setupSecrets struct {
	mu     sync.Mutex
	values map[string]string
	onSet  func(string)
}

func (s *setupSecrets) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	if s.onSet != nil {
		s.onSet(value)
	}
	return nil
}

func (s *setupSecrets) Get(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value, ok := s.values[key]; ok {
		return value, nil
	}
	return "", providers.ErrSecretNotFound
}

func (s *setupSecrets) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, key)
	return nil
}

type fakeOAuth struct {
	url              string
	challenge        string
	account          string
	tokenScope       string
	invalidGrant     bool
	tokenReply       string
	entered, proceed chan struct{}
	identityCalls    atomic.Int32
	tokenCalls       atomic.Int32
}

func fakeSetupProvider(t *testing.T) *fakeOAuth {
	t.Helper()
	f := &fakeOAuth{account: "expected-account", tokenScope: "read"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/authorize":
			q := r.URL.Query()
			f.challenge = q.Get("code_challenge")
			state := q.Get("state")
			if q.Get("client_id") != "local-app" || state == "" || f.challenge == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_verifier") != "" {
				http.Error(w, "invalid fixture authorization", http.StatusBadRequest)
				return
			}
			w.Header().Set("Location", q.Get("redirect_uri")+"?code=fixture-code&state="+url.QueryEscape(state))
			w.WriteHeader(http.StatusFound)
		case "/token":
			f.tokenCalls.Add(1)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid fixture token form", http.StatusBadRequest)
				return
			}
			user, secret, ok := r.BasicAuth()
			if !ok || user != "local-app" || secret != "confidential-fixture-secret" {
				http.Error(w, "wrong client", http.StatusUnauthorized)
				return
			}
			if f.entered != nil {
				close(f.entered)
				<-f.proceed
			}
			if r.Form.Get("grant_type") == "authorization_code" {
				hash := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if r.Form.Get("code") != "fixture-code" || base64.RawURLEncoding.EncodeToString(hash[:]) != f.challenge ||
					r.Form.Get("redirect_uri") != f.url+"/callback" {
					http.Error(w, "PKCE binding missing", http.StatusBadRequest)
					return
				}
			} else if r.Form.Get("refresh_token") != "refresh-fixture-one" {
				http.Error(w, "old refresh token missing", http.StatusBadRequest)
				return
			}
			if f.invalidGrant {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = fmt.Fprint(w, `{"error":"invalid_grant","error_description":"raw-provider-secret"}`)
				return
			}
			if f.tokenReply != "" {
				_, _ = fmt.Fprint(w, f.tokenReply)
				return
			}
			if r.Form.Get("grant_type") == "refresh_token" {
				_, _ = fmt.Fprint(w, `{"access_token":"new-access-fixture","refresh_token":"refresh-fixture-two","expires_in":3600,"token_type":"Bearer"}`)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-fixture", "refresh_token": "refresh-fixture-one", "expires_in": 3600, "token_type": "Bearer", "scope": f.tokenScope})
		case "/account":
			f.identityCalls.Add(1)
			if auth := r.Header.Get("Authorization"); auth != "Bearer access-fixture" && auth != "Bearer new-access-fixture" {
				http.Error(w, "token missing", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": f.account})
		default:
			http.NotFound(w, r)
		}
	}))
	f.url = server.URL
	t.Cleanup(server.Close)
	return f
}

func setupFixture(t *testing.T) (*syntheticReplyFixture, *Setup, *setupSecrets, *fakeOAuth) {
	t.Helper()
	f := syntheticReplies(t)
	provider := fakeSetupProvider(t)
	d := f.snap.Definitions["synthetic"]
	required := true
	d.Fields = []setupField{
		{Key: "client_id", Label: "Client ID", Scope: "app", Kind: "text", Required: &required},
		{Key: "client_secret", Label: "Client secret", Scope: "app", Kind: "secret_reference", Required: &required},
		{Key: "connection_secret", Label: "Connection secret", Scope: "connection", Kind: "secret_reference", Required: new(bool)},
	}
	d.OAuth = &oauthProfile{AuthorizationURL: provider.url + "/authorize", TokenURL: provider.url + "/token", AccountURL: provider.url + "/account",
		RedirectURL: provider.url + "/callback", ClientIDField: "client_id", ClientSecretField: "client_secret", Scopes: []string{"read", "reply"},
		EventScopes: map[api.ConnectorWorkerEventType][]string{api.MessageReceived: {"read"}},
		JobScopes:   map[api.ConnectorWorkerJobKind][]string{api.Reply: {"reply"}}}
	f.snap.Definitions["synthetic"] = d
	for id, record := range f.snap.Connections {
		record.ExpectedAccount = "expected-account"
		f.snap.Connections[id] = record
	}
	saveSnapshot(t, f.home, f.snap)
	secrets := &setupSecrets{values: map[string]string{}}
	s := fixtureLifecycle(f).ConnectorSetup(secrets)
	a, err := s.SaveValues(t.Context(), "app", "fixture-app", operator.ConnectorSetupSettings{Revision: "initial", Values: map[string]any{"client_id": "local-app"}})
	if err != nil {
		t.Fatal(err)
	}
	status, err := s.SaveSecret(t.Context(), "app", "fixture-app", "client_secret", "confidential-fixture-secret", a.Revision)
	if err != nil || status.Secrets["client_secret"] != "configured" {
		t.Fatalf("secret state: %+v %v", status, err)
	}
	return f, s, secrets, provider
}

func callbackFixture(t *testing.T, s *Setup, id string) string {
	t.Helper()
	start, err := s.StartOAuth(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, start.AuthorizationUrl, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("fake provider authorization response: %s", res.Status)
	}
	return res.Header.Get("Location")
}

func TestConnectorSetupOAuthPartialConsentAndRefresh(t *testing.T) {
	f, s, secrets, provider := setupFixture(t)
	ctx := t.Context()
	redirect := callbackFixture(t, s, "acct-a")
	view, err := s.CompleteOAuth(ctx, "acct-a", redirect)
	if err != nil || view.Authorization != "linked" || view.EventSource != "unconfigured" || len(view.EventTypes) != 1 || len(view.JobKinds) != 0 {
		t.Fatalf("partial consent was not enforced: %+v %v", view, err)
	}
	self := readSelf(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""))
	if len(self.Capabilities.EventTypes) != 1 || len(self.Capabilities.JobKinds) != 0 {
		t.Fatalf("worker escaped consent: %+v", self.Capabilities)
	}
	if _, err := s.CompleteOAuth(ctx, "acct-a", redirect); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("callback replay: %v", err)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"confidential-fixture-secret", "access-fixture", "refresh-fixture-one", "fixture-code"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("setup view disclosed a secret")
		}
	}
	old, err := f.ledger.setupLink(ctx, "acct-a")
	if err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	s = fixtureLifecycle(f).ConnectorSetup(secrets)
	view, err = s.RefreshOAuth(ctx, "acct-a")
	if err != nil || view.Authorization != "linked" || len(view.GrantedScopes) != 1 {
		t.Fatalf("refresh: %+v %v", view, err)
	}
	if _, err := secrets.Get(ctx, old.Ref); !errors.Is(err, providers.ErrSecretNotFound) {
		t.Fatal("old refresh bundle was retained")
	}
	provider.invalidGrant = true
	// The fixture recognizes the first refresh token. Restore a legitimate
	// first bundle for this separate definitive invalid_grant response.
	stored, err := f.ledger.setupLink(ctx, "acct-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.Set(ctx, stored.Ref, `{"refresh_token":"refresh-fixture-one"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RefreshOAuth(ctx, "acct-a"); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("revoked provider grant: %v", err)
	}
	view, err = s.View(ctx, "connection", "acct-a")
	if err != nil || view.Authorization != "reconnect_required" {
		t.Fatalf("revoked refresh left grants ready: %+v %v", view, err)
	}
}

func TestConnectorSetupOAuthRefusesWrongAccountAndStaleFlow(t *testing.T) {
	f, s, _, provider := setupFixture(t)
	ctx := t.Context()
	redirect := callbackFixture(t, s, "acct-a")
	if _, err := s.CompleteOAuth(ctx, "acct-b", redirect); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("cross-account flow: %v", err)
	}
	if _, err := s.CompleteOAuth(ctx, "acct-a", strings.Replace(redirect, "/callback", "/wrong", 1)); !errors.Is(err, ErrSetupInvalid) {
		t.Fatalf("redirect mismatch: %v", err)
	}
	provider.account = "wrong-account"
	if _, err := s.CompleteOAuth(ctx, "acct-a", redirect); !errors.Is(err, ErrSetupAuthority) {
		t.Fatalf("wrong account linked: %v", err)
	}
	f.now = f.now.Add(11 * time.Minute)
	redirect = callbackFixture(t, s, "acct-a")
	f.now = f.now.Add(11 * time.Minute)
	if _, err := s.CompleteOAuth(ctx, "acct-a", redirect); !errors.Is(err, ErrSetupStale) {
		t.Fatalf("expired flow linked: %v", err)
	}
}

func TestConnectorSetupFindsDuplicateAccountAndProtectsProfileRollback(t *testing.T) {
	f, s, _, _ := setupFixture(t)
	ctx := t.Context()
	if _, err := s.CompleteOAuth(ctx, "acct-a", callbackFixture(t, s, "acct-a")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteOAuth(ctx, "acct-b", callbackFixture(t, s, "acct-b")); !errors.Is(err, ErrSetupAccountInUse) {
		t.Fatalf("same account linked under two connections: %v", err)
	}
	if _, err := s.CompleteOAuth(ctx, "acct-a", callbackFixture(t, s, "acct-a")); err != nil {
		t.Fatalf("same-account reconnect: %v", err)
	}
	d := f.snap.Definitions["synthetic"]
	d.OAuth = nil
	f.snap.Definitions["synthetic"] = d
	saveSnapshot(t, f.home, f.snap)
	self := readSelf(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""))
	if len(self.Capabilities.EventTypes) != 0 || len(self.Capabilities.JobKinds) != 0 {
		t.Fatalf("profile rollback bypassed consent: %+v", self)
	}
	revoked, err := s.RevokeOAuth(ctx, "acct-a")
	if err != nil || revoked.Authorization != "revoked" {
		t.Fatalf("could not revoke a managed link after profile removal: %+v %v", revoked, err)
	}

}

func TestConnectorSetupViewRecoversPendingCallback(t *testing.T) {
	f, setup, secrets, _ := setupFixture(t)
	before, err := setup.View(t.Context(), "connection", "acct-a")
	if err != nil || before.OauthPendingUntil != nil {
		t.Fatalf("setup without a pending authorization: %+v %v", before, err)
	}
	redirect := callbackFixture(t, setup, "acct-a")
	reopened := fixtureLifecycle(f).ConnectorSetup(secrets)
	pending, err := reopened.View(t.Context(), "connection", "acct-a")
	if err != nil || pending.OauthPendingUntil == nil || !pending.OauthPendingUntil.After(f.now) {
		t.Fatalf("active callback was not visible to a reopened setup view: %+v %v", pending, err)
	}
	other, err := reopened.View(t.Context(), "connection", "acct-b")
	if err != nil || other.OauthPendingUntil != nil {
		t.Fatalf("callback readiness crossed account scope: %+v %v", other, err)
	}
	linked, err := reopened.CompleteOAuth(t.Context(), "acct-a", redirect)
	if err != nil || linked.Authorization != "linked" || linked.OauthPendingUntil != nil {
		t.Fatalf("callback did not complete across a reopened setup view: %+v %v", linked, err)
	}
}

func TestNewStoppedOAuthAccountCanLinkBeforeWorkerAdmission(t *testing.T) {
	f, setup, _, provider := setupFixture(t)
	setup.home = f.home
	raw, err := readSnapshot(f.home)
	if err != nil {
		t.Fatal(err)
	}
	created := raw.Connections["acct-a"]
	created.Enabled = false
	created.Generation = 1
	created.ExpectedAccount = "new-account"
	created.SetupPending = true
	raw.Connections["new-account"] = created
	saveSnapshot(t, f.home, raw)
	provider.account = "new-account"
	view, err := setup.View(t.Context(), "connection", "new-account")
	if err != nil || !flag(view.OauthStartAllowed) {
		t.Fatalf("stopped setup: %+v %v", view, err)
	}
	callback := callbackFixture(t, setup, "new-account")
	view, err = setup.CompleteOAuth(t.Context(), "new-account", callback)
	if err != nil || view.Authorization != "linked" || len(view.EventTypes) != 0 || len(view.JobKinds) != 0 {
		t.Fatalf("linked stopped account: %+v %v", view, err)
	}
	target, err := resolveSetup(raw, "connection", "new-account")
	if err != nil {
		t.Fatal(err)
	}
	if setup.oauthCanAuthorize(target, accessPolicy{Cutoffs: map[string]cutoff{"new-account": {Generation: 1}}}) {
		t.Fatal("cutoff allowed setup")
	}
}
