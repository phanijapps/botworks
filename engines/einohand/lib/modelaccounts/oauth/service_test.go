package oauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/providers"
)

type secrets struct {
	blockSet func(context.Context) error
	mu       sync.Mutex
	values   map[string]string
}

func (s *secrets) Set(ctx context.Context, key, value string) error {
	if s.blockSet != nil {
		if err := s.blockSet(ctx); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	return nil
}
func (s *secrets) Get(_ context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[key]
	if !ok {
		return "", providers.ErrSecretNotFound
	}
	return v, nil
}
func (s *secrets) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, key)
	return nil
}

type namespace map[string]bool

func (n namespace) ReserveAccountName(name string) error {
	if _, ok := n[name]; ok {
		return providers.ErrNameExists
	}
	n[name] = false
	return nil
}
func (n namespace) ReleaseAccountName(name string) {
	if !n[name] {
		delete(n, name)
	}
}
func (n namespace) CommitAccountName(name string) { n[name] = true }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeIssuer struct {
	t                          *testing.T
	key                        *rsa.PrivateKey
	auth                       *url.URL
	clientID, subject, granted string
	mutate                     func(*claims)
	badSignature               bool
	beforeExchange             func(*http.Request) error
	invalidGrantOnce           bool
	exchanges                  atomic.Int32
	jwks                       atomic.Int32
}

func (f *fakeIssuer) sign(c claims) string {
	f.t.Helper()
	encode := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			f.t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	unsigned := encode(jwtHeader{Algorithm: "RS256", KeyID: "test-key"}) + "." + encode(c)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		f.t.Fatal(err)
	}
	if f.badSignature {
		signature[0] ^= 1
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}
func response(v any) *http.Response {
	raw, _ := json.Marshal(v)
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw)))}
}
func (f *fakeIssuer) transport(r *http.Request) (*http.Response, error) {
	switch r.URL.String() {
	case tokenURL:
		f.exchanges.Add(1)
		if f.beforeExchange != nil {
			if err := f.beforeExchange(r); err != nil {
				return nil, err
			}
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		form, err := url.ParseQuery(string(raw))
		if err != nil {
			return nil, err
		}
		expected := f.auth.Query()
		digest := sha256.Sum256([]byte(form.Get("code_verifier")))
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || form.Get("client_id") != f.clientID || form.Get("code") != "test-code" || form.Get("grant_type") != "authorization_code" || form.Get("redirect_uri") != expected.Get("redirect_uri") || form.Get("resource") != resource || base64.RawURLEncoding.EncodeToString(digest[:]) != expected.Get("code_challenge") {
			f.t.Error("incorrect exchange form")
			return nil, errors.New("bad form")
		}
		if f.invalidGrantOnce && f.exchanges.Load() == 1 {
			reply := response(map[string]string{"error": "invalid_grant"})
			reply.StatusCode = 400
			return reply, nil
		}
		c := claims{Issuer: issuer, Subject: f.subject, Audience: json.RawMessage(`"` + f.clientID + `"`), Nonce: expected.Get("nonce"), Expiry: time.Now().Add(time.Hour).Unix(), Email: "same@example.test", EmailVerified: true}
		if f.mutate != nil {
			f.mutate(&c)
		}
		return response(tokenResponse{AccessToken: "test-access", RefreshToken: "test-refresh", IDToken: f.sign(c), TokenType: "Bearer", ExpiresIn: 3600, Scope: f.granted}), nil
	case jwksURL:
		f.jwks.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
			f.t.Error("unexpected JWKS request")
		}
		return response(keySet{Keys: []jwk{{KeyID: "test-key", Type: "RSA", Algorithm: "RS256", Use: "sig", Modulus: base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()), Exponent: base64.RawURLEncoding.EncodeToString(big.NewInt(int64(f.key.E)).Bytes())}}}), nil
	default:
		f.t.Error("unexpected external destination")
		return nil, errors.New("unexpected destination")
	}
}
func setup(t *testing.T) (*Service, *fakeIssuer, *modelaccounts.Store) {
	t.Helper()
	return setupWithSecrets(t, &secrets{values: map[string]string{}})
}
func setupWithSecrets(t *testing.T, backing *secrets) (*Service, *fakeIssuer, *modelaccounts.Store) {
	t.Helper()
	paths := config.NewPaths(t.TempDir())
	store, err := modelaccounts.Open(paths, backing)
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIssuer{t: t, key: key, clientID: "oaiapp_test", subject: "test-subject", granted: scope}
	s := New(t.Context(), store, namespace{}, "Botworks")
	s.client = newHTTPClient(roundTrip(f.transport))
	s.launch = func(address string) error {
		u, err := url.Parse(address)
		if err == nil {
			f.auth = u
		}
		return err
	}
	t.Cleanup(s.Close)
	return s, f, store
}
func begin(t *testing.T, s *Service, f *fakeIssuer, request Request) Status {
	t.Helper()
	status, err := s.Begin(request)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != Waiting || status.ID == "" || f.auth.Scheme != "https" || f.auth.Host != "auth.openai.com" || f.auth.Path != "/api/accounts/authorize" {
		t.Fatal("invalid launch")
	}
	q := f.auth.Query()
	cb, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || cb.Hostname() != "127.0.0.1" || cb.Scheme != "http" || cb.Path != callbackPath || cb.Port() == "" || q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != scope || q.Get("resource") != resource || q.Get("ext_agent_host_id") == "" {
		t.Fatal("invalid authorization parameters")
	}
	return status
}
func callbackURL(f *fakeIssuer, changes map[string]string) string {
	q := url.Values{"state": {f.auth.Query().Get("state")}, "code": {"test-code"}, "client_id": {f.clientID}, "iss": {issuer}}
	for k, v := range changes {
		if v == "" {
			q.Del(k)
		} else {
			q.Set(k, v)
		}
	}
	return f.auth.Query().Get("redirect_uri") + "?" + q.Encode()
}
func visit(t *testing.T, address string) int {
	t.Helper()
	c := &http.Client{Timeout: 5 * time.Second}
	r, err := c.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	if r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Referrer-Policy") != "no-referrer" || strings.Contains(string(body), "test-code") || strings.Contains(string(body), "test-access") {
		t.Fatal("unsafe callback response")
	}
	return r.StatusCode
}
func poll(t *testing.T, s *Service, id string, want State) Status {
	t.Helper()
	got, err := s.Poll(id)
	if err != nil || got.State != want {
		t.Fatalf("expected %s, got %s (%v)", want, got.State, err)
	}
	return got
}

func TestRegistrationAndReconsent(t *testing.T) {
	s, f, store := setup(t)
	f.granted = "openid profile email"
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt-first"})
	initial := f.auth.Query()
	if initial.Get("client_id") != initialClient || initial.Get("agent_name_hint") != "Botworks" {
		t.Fatal("wrong registration parameters")
	}
	if len(store.List()) != 0 {
		t.Fatal("registration published before verified callback")
	}
	if _, err := s.Begin(Request{Mode: Register, Provider: "other"}); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent attempt allowed")
	}
	if visit(t, callbackURL(f, map[string]string{"state": "wrong"})) != 400 || f.exchanges.Load() != 0 {
		t.Fatal("wrong state exchanged")
	}
	poll(t, s, a.ID, Waiting)
	if visit(t, callbackURL(f, nil)) != 200 {
		t.Fatal("valid callback failed")
	}
	result := poll(t, s, a.ID, PlanDisabled)
	if result.Account == nil || result.Account.Enabled || result.Account.PlanGranted || len(store.List()) != 1 {
		t.Fatal("identity-only account not retained disabled")
	}
	safe, _ := json.Marshal(result)
	if strings.Contains(string(safe), f.clientID) || strings.Contains(string(safe), "test-refresh") || strings.Contains(string(safe), "http://") {
		t.Fatal("secret leaked through poll")
	}
	f.granted = scope
	b := begin(t, s, f, Request{Mode: EnablePlan, AccountID: result.Account.ID, Generation: result.Account.Generation})
	next := f.auth.Query()
	if next.Get("client_id") != f.clientID || next.Has("agent_name_hint") || next.Get("prompt") != "consent" || next.Has("id_token_hint") || next.Has("login_hint") || next.Get("ext_agent_host_id") != initial.Get("ext_agent_host_id") || next.Get("state") == initial.Get("state") || next.Get("nonce") == initial.Get("nonce") || next.Get("code_challenge") == initial.Get("code_challenge") {
		t.Fatal("reconsent did not preserve registration and renew proof")
	}
	if visit(t, callbackURL(f, map[string]string{"client_id": ""})) != 200 {
		t.Fatal("returning callback failed")
	}
	connected := poll(t, s, b.ID, Connected)
	if connected.Account.ID != result.Account.ID || !connected.Account.Enabled || connected.Account.Generation != result.Account.Generation+1 {
		t.Fatal("reconsent failed to enable same registration")
	}
	f.clientID = "oaiapp_second"
	c := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt-second"})
	if visit(t, callbackURL(f, nil)) != 200 {
		t.Fatal("second account failed")
	}
	other := poll(t, s, c.ID, Connected)
	if other.Account.ID == connected.Account.ID || len(store.List()) != 2 {
		t.Fatal("same-email workspace alias")
	}
}
func TestAuthorizationRejections(t *testing.T) {
	cases := []struct {
		name         string
		change       map[string]string
		mutate       func(*claims)
		badSignature bool
		want         State
		exchanges    int32
	}{
		{name: "denied", change: map[string]string{"error": "access_denied", "code": ""}, want: Denied},
		{name: "missing issued client", change: map[string]string{"client_id": ""}, want: Failed},
		{name: "wrong response issuer", change: map[string]string{"iss": "https://evil.test"}, want: Failed},
		{name: "wrong nonce", mutate: func(c *claims) { c.Nonce = "different" }, want: Failed, exchanges: 1},
		{name: "wrong audience", mutate: func(c *claims) { c.Audience = json.RawMessage(`"other"`) }, want: Failed, exchanges: 1},
		{name: "wrong issuer", mutate: func(c *claims) { c.Issuer = "https://evil.test" }, want: Failed, exchanges: 1},
		{name: "expired token", mutate: func(c *claims) { c.Expiry = time.Now().Add(-time.Hour).Unix() }, want: Failed, exchanges: 1},
		{name: "bad signature", badSignature: true, want: Failed, exchanges: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, f, store := setup(t)
			f.mutate = tc.mutate
			f.badSignature = tc.badSignature
			a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
			visit(t, callbackURL(f, tc.change))
			poll(t, s, a.ID, tc.want)
			if len(store.List()) != 0 || f.exchanges.Load() != tc.exchanges {
				t.Fatal("invalid authorization published or wrong exchange count")
			}
		})
	}
}
func TestCancelAndReplayDuringExchange(t *testing.T) {
	s, f, store := setup(t)
	entered, release := make(chan struct{}), make(chan struct{})
	f.beforeExchange = func(r *http.Request) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-r.Context().Done():
			return r.Context().Err()
		}
	}
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	address := callbackURL(f, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c := &http.Client{Timeout: 5 * time.Second}
		r, err := c.Get(address)
		if err == nil {
			r.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("exchange did not start")
	}
	if visit(t, address) != http.StatusGone {
		t.Fatal("replay admitted")
	}
	result, err := s.Cancel(a.ID)
	if err != nil || result.State != Canceled {
		t.Fatal("cancel failed", err)
	}
	close(release)
	<-done
	poll(t, s, a.ID, Canceled)
	if len(store.List()) != 0 || f.exchanges.Load() != 1 {
		t.Fatal("late or replayed callback published")
	}
}
func TestExpiryAndBrowserFailure(t *testing.T) {
	s, f, store := setup(t)
	s.lifetime = 30 * time.Millisecond
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	deadline := time.Now().Add(2 * time.Second)
	for {
		status, err := s.Poll(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == Expired {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("attempt not expired")
		}
		time.Sleep(time.Millisecond)
	}
	if len(store.List()) != 0 || f.exchanges.Load() != 0 {
		t.Fatal("expiry published")
	}
	s.launch = func(string) error { return errors.New("launcher error") }
	result, err := s.Begin(Request{Mode: Register, Provider: "chatgpt"})
	if !errors.Is(err, ErrUnavailable) || result.State != Failed {
		t.Fatal("browser failure not sanitized")
	}
}

func TestInvalidGrantRetriesIssuedClient(t *testing.T) {
	s, f, store := setup(t)
	f.invalidGrantOnce = true
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	initial := f.auth.Query()
	if visit(t, callbackURL(f, nil)) != 200 {
		t.Fatal("retry was not launched")
	}
	poll(t, s, a.ID, Waiting)
	next := f.auth.Query()
	if next.Get("client_id") != f.clientID || next.Has("agent_name_hint") || next.Get("state") == initial.Get("state") || next.Get("code_challenge") == initial.Get("code_challenge") || next.Get("nonce") == initial.Get("nonce") {
		t.Fatal("fresh grant did not reuse issued client")
	}
	if visit(t, callbackURL(f, map[string]string{"client_id": ""})) != 200 {
		t.Fatal("retry failed")
	}
	poll(t, s, a.ID, Connected)
	if len(store.List()) != 1 || f.exchanges.Load() != 2 {
		t.Fatal("retry created duplicate registration")
	}
}

func TestReserveProviderBeforeLaunch(t *testing.T) {
	s, f, store := setup(t)
	n := s.namespace.(namespace)
	n["taken"] = true
	if _, err := s.Begin(Request{Mode: Register, Provider: "taken"}); !errors.Is(err, providers.ErrNameExists) || f.auth != nil {
		t.Fatal("conflicting name reached browser")
	}
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	if _, ok := n["chatgpt"]; !ok {
		t.Fatal("reservation missing")
	}
	if _, err := s.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := n["chatgpt"]; ok || len(store.List()) != 0 {
		t.Fatal("reservation leaked on cancellation")
	}
}

func TestCancelDuringCredentialStaging(t *testing.T) {
	entered := make(chan struct{})
	backing := &secrets{values: map[string]string{}, blockSet: func(ctx context.Context) error { close(entered); <-ctx.Done(); return ctx.Err() }}
	s, f, store := setupWithSecrets(t, backing)
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	address := callbackURL(f, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c := &http.Client{Timeout: 5 * time.Second}
		r, err := c.Get(address)
		if err == nil {
			r.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("keyring stage not reached")
	}
	canceled := make(chan error, 1)
	go func() { _, err := s.Cancel(a.ID); canceled <- err }()
	select {
	case err := <-canceled:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel blocked behind credential stage")
	}
	<-done
	poll(t, s, a.ID, Canceled)
	if len(store.List()) != 0 {
		t.Fatal("canceled stage published")
	}
	if _, ok := s.namespace.(namespace)["chatgpt"]; ok {
		t.Fatal("canceled stage leaked reservation")
	}
}

func TestReauthorizeRejectsDifferentSubject(t *testing.T) {
	s, f, store := setup(t)
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	visit(t, callbackURL(f, nil))
	account := poll(t, s, a.ID, Connected).Account
	f.subject = "another-subject"
	b := begin(t, s, f, Request{Mode: Reauthorize, AccountID: account.ID, Generation: account.Generation})
	if f.auth.Query().Has("prompt") {
		t.Fatal("routine reauth forced consent")
	}
	visit(t, callbackURL(f, nil))
	poll(t, s, b.ID, Failed)
	if store.List()[0].Generation != account.Generation {
		t.Fatal("wrong subject replaced credentials")
	}
}

func TestProtocolRejectsRedirect(t *testing.T) {
	calls := 0
	client := newHTTPClient(roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			t.Error("followed redirect")
		}
		reply := response(map[string]string{})
		reply.StatusCode = http.StatusTemporaryRedirect
		reply.Header.Set("Location", "https://evil.test/receive")
		return reply, nil
	}))
	a := &attempt{redirect: "http://127.0.0.1:32123/auth/callback", verifier: "test"}
	if _, err := exchange(t.Context(), client, a, "code", "oaiapp_test"); !errors.Is(err, errExchange) || calls != 1 {
		t.Fatal("redirect accepted")
	}
}

func TestRejectedIdentityDoesNotReuseIssuedClient(t *testing.T) {
	s, f, _ := setup(t)
	f.badSignature = true
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	visit(t, callbackURL(f, nil))
	poll(t, s, a.ID, Failed)
	f.badSignature = false
	b := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	if f.auth.Query().Get("client_id") != initialClient {
		t.Fatal("rejected identity reused issued client")
	}
	if _, err := s.Cancel(b.ID); err != nil {
		t.Fatal(err)
	}
}

func TestVerifiedRetryBindsSubject(t *testing.T) {
	fail := true
	backing := &secrets{values: map[string]string{}, blockSet: func(context.Context) error {
		if fail {
			return errors.New("keyring unavailable")
		}
		return nil
	}}
	s, f, store := setupWithSecrets(t, backing)
	a := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	visit(t, callbackURL(f, nil))
	poll(t, s, a.ID, Failed)
	fail = false
	f.subject = "different-subject"
	b := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	if f.auth.Query().Get("client_id") != f.clientID {
		t.Fatal("recoverable verified registration lost issued client")
	}
	visit(t, callbackURL(f, nil))
	poll(t, s, b.ID, Failed)
	if len(store.List()) != 0 {
		t.Fatal("retry accepted a different verified subject")
	}
	c := begin(t, s, f, Request{Mode: Register, Provider: "chatgpt"})
	if f.auth.Query().Get("client_id") != initialClient {
		t.Fatal("rejected retry remained selected")
	}
	if _, err := s.Cancel(c.ID); err != nil {
		t.Fatal(err)
	}
}
