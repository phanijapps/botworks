package connectorworker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"

	operator "zbot/daemon/server/apigen"
)

const setupLifetime = 10 * time.Minute

func stateDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// StartOAuth records a one-use state and sends only the S256 challenge to the provider.
func (s *Setup) StartOAuth(ctx context.Context, id string) (operator.ConnectorOAuthStart, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	cfg, err := s.oauthConfig(ctx, id, true)
	if err != nil {
		return operator.ConnectorOAuthStart{}, err
	}
	state, verifier := rand.Text(), rand.Text()+rand.Text()
	ref, err := s.stageSecret(ctx, verifier)
	if err != nil {
		return operator.ConnectorOAuthStart{}, err
	}
	expires := lifecycleTime(s.ledger.clockMillis()).Add(setupLifetime)
	if err := s.ledger.saveSetupFlow(ctx, id, setupFlow{Stamp: cfg.stamp, State: stateDigest(state), Ref: ref, Expires: expires.UnixMilli()}); err != nil {
		return operator.ConnectorOAuthStart{}, err
	}
	s.markReferenceReady(ctx, ref)
	profile := cfg.target.def.OAuth
	u, err := syntheticURL(profile.AuthorizationURL)
	if err != nil {
		return operator.ConnectorOAuthStart{}, ErrSetupInvalid
	}
	sum := sha256.Sum256([]byte(verifier))
	u.RawQuery = url.Values{"response_type": {"code"}, "client_id": {cfg.client}, "redirect_uri": {profile.RedirectURL},
		"scope": {strings.Join(profile.Scopes, " ")}, "state": {state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}}.Encode()
	return operator.ConnectorOAuthStart{AuthorizationUrl: u.String(), ExpiresAt: expires.UTC()}, nil
}

// CompleteOAuth consumes the bound callback and commits only a verified identity.
func (s *Setup) CompleteOAuth(ctx context.Context, id, redirect string) (operator.ConnectorSetupView, error) {
	cfg, flow, code, verifier, err := s.claimCallback(ctx, id, redirect)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	defer s.dropCallback(ctx, id, flow.Ref)
	token, grants, err := s.exchange(ctx, cfg, flow.Ref, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {cfg.target.def.OAuth.RedirectURL}}, cfg.target.def.OAuth.Scopes)
	if errors.Is(err, errProviderInvalidGrant) {
		return operator.ConnectorSetupView{}, ErrSetupProvider
	}
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	return s.commitOAuth(ctx, cfg, flow.Ref, token, grants)
}

func (s *Setup) claimCallback(ctx context.Context, id, redirect string) (oauthContext, setupFlow, string, string, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	cfg, err := s.oauthConfig(ctx, id, true)
	if err != nil {
		return cfg, setupFlow{}, "", "", err
	}
	flow, err := s.ledger.setupFlow(ctx, id)
	if err != nil {
		return cfg, flow, "", "", err
	}
	code, state, err := parseCallback(redirect, cfg.target.def.OAuth.RedirectURL)
	if err != nil {
		return cfg, flow, "", "", err
	}
	if flow.Stamp != cfg.stamp || flow.Claimed || flow.Expires <= s.ledger.clockMillis() ||
		subtle.ConstantTimeCompare([]byte(flow.State), []byte(stateDigest(state))) != 1 {
		return cfg, flow, "", "", ErrSetupStale
	}
	verifier, err := s.secrets.Get(ctx, flow.Ref)
	if err != nil || verifier == "" {
		return cfg, flow, "", "", ErrSetupSecret
	}
	if err := s.ledger.claimSetupFlow(ctx, id, flow); err != nil {
		return cfg, flow, "", "", err
	}
	return cfg, flow, code, verifier, nil
}

func parseCallback(raw, expected string) (string, string, error) {
	if len(raw) > 8192 {
		return "", "", ErrSetupInvalid
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" {
		return "", "", ErrSetupInvalid
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(values) != 2 || len(values["code"]) != 1 || len(values["state"]) != 1 {
		return "", "", ErrSetupInvalid
	}
	u.RawQuery = ""
	if u.String() != expected || !safeOAuthToken(values.Get("code")) || !identifier.MatchString(values.Get("state")) {
		return "", "", ErrSetupInvalid
	}
	return values.Get("code"), values.Get("state"), nil
}

func (s *Setup) dropCallback(ctx context.Context, id, ref string) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	if err := s.ledger.clearSetupFlow(ctx, id, ref); err == nil {
		s.reap(ctx)
	}
}

// RefreshOAuth rotates the verified account's credential bundle.
func (s *Setup) RefreshOAuth(ctx context.Context, id string) (operator.ConnectorSetupView, error) {
	s.refresh.Lock()
	defer s.refresh.Unlock()
	cfg, old, err := s.refreshInputs(ctx, id)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	token, grants, err := s.exchange(ctx, cfg, "", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {old.Refresh}}, cfg.link.Scopes)
	if errors.Is(err, errProviderInvalidGrant) {
		return operator.ConnectorSetupView{}, s.invalidateRefresh(ctx, cfg)
	}
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if token.Refresh == "" {
		token.Refresh = old.Refresh
	}
	return s.commitOAuth(ctx, cfg, "", token, grants)
}

func (s *Setup) refreshInputs(ctx context.Context, id string) (oauthContext, oauthTokens, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	cfg, err := s.oauthConfig(ctx, id, true)
	if err != nil {
		return cfg, oauthTokens{}, err
	}
	if cfg.link.Ref == "" || cfg.link.Revoked || cfg.link.Stamp != cfg.stamp {
		return cfg, oauthTokens{}, ErrSetupStale
	}
	value, err := s.secrets.Get(ctx, cfg.link.Ref)
	var token oauthTokens
	if err != nil || json.Unmarshal([]byte(value), &token) != nil || token.Refresh == "" {
		return cfg, token, ErrSetupSecret
	}
	return cfg, token, nil
}

func (s *Setup) commitOAuth(ctx context.Context, original oauthContext, flowRef string, token oauthTokens, grants []string) (operator.ConnectorSetupView, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	id := original.target.id
	current, err := s.checkOAuthCurrent(ctx, original, flowRef)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if token.expires <= s.ledger.clockMillis() {
		return operator.ConnectorSetupView{}, ErrSetupProvider
	}
	raw, err := json.Marshal(token)
	if err != nil {
		return operator.ConnectorSetupView{}, ErrSetupProvider
	}
	ref, err := s.stageSecret(ctx, string(raw))
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if token.expires <= s.ledger.clockMillis() {
		return operator.ConnectorSetupView{}, ErrSetupProvider
	}
	if flowRef != "" {
		flow, err := s.ledger.setupFlow(ctx, id)
		if err != nil || flow.Expires <= s.ledger.clockMillis() {
			return operator.ConnectorSetupView{}, ErrSetupStale
		}
	}
	epoch := original.link.Epoch
	if flowRef != "" {
		epoch = rand.Text()
	}
	link := accountLink{Stamp: current.stamp, Account: current.target.record.ExpectedAccount, Ref: ref, Scopes: grants,
		Expires: token.expires, Epoch: epoch}
	if err := s.ledger.saveSetupLink(ctx, id, current.target.appID, link); err != nil {
		return operator.ConnectorSetupView{}, err
	}
	s.markReferenceReady(ctx, ref)
	s.reap(ctx)
	return s.view(ctx, current.target)
}

func (s *Setup) verifyOAuthCurrent(ctx context.Context, original oauthContext, flowRef string) error {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	_, err := s.checkOAuthCurrent(ctx, original, flowRef)
	return err
}

func (s *Setup) checkOAuthCurrent(ctx context.Context, original oauthContext, flowRef string) (oauthContext, error) {
	id := original.target.id
	current, err := s.oauthConfig(ctx, id, false)
	if err != nil {
		return current, err
	}
	if current.stamp != original.stamp || current.link.Ref != original.link.Ref || current.link.Revoked != original.link.Revoked {
		return current, ErrSetupStale
	}
	if flowRef != "" {
		flow, err := s.ledger.setupFlow(ctx, id)
		if err != nil || flow.Ref != flowRef || !flow.Claimed || flow.Expires <= s.ledger.clockMillis() {
			return current, ErrSetupStale
		}
	}
	return current, nil
}

func (s *Setup) invalidateRefresh(parent context.Context, cfg oauthContext) error {
	// A verified invalid_grant ends this bundle even if the operator has
	// disconnected. The reference comparison preserves any newer bundle.
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	// Budget the durable write after obtaining authority. Keyring work can
	// hold this lock longer than the database deadline.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	link, err := s.ledger.setupLink(ctx, cfg.target.id)
	if err != nil {
		return err
	}
	if link.Ref == "" || link.Ref != cfg.link.Ref {
		return ErrSetupStale
	}
	link.Ref, link.Reconnect = "", true
	if err := s.ledger.saveSetupLink(ctx, cfg.target.id, cfg.target.appID, link); err != nil {
		return err
	}
	s.reap(ctx)
	return ErrSetupStale
}

// RevokeOAuth cuts local scope authority and schedules deletion of the keyring bundle.
func (s *Setup) RevokeOAuth(ctx context.Context, id string) (operator.ConnectorSetupView, error) {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	raw, err := s.service.read()
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	t, err := resolveSetup(raw, "connection", id)
	if err != nil {
		return operator.ConnectorSetupView{}, err
	}
	if t.def.OAuth == nil && !t.record.oAuthRequired {
		return operator.ConnectorSetupView{}, ErrSetupInvalid
	}
	if err := s.ledger.revokeSetup(ctx, id); err != nil {
		return operator.ConnectorSetupView{}, err
	}
	s.reap(ctx)
	return s.view(ctx, t)
}

func (s *Setup) oauthConfig(ctx context.Context, id string, loadSecret bool) (oauthContext, error) {
	var out oauthContext
	raw, err := s.service.read()
	if err != nil {
		return out, err
	}
	t, err := resolveSetup(raw, "connection", id)
	if err != nil {
		return out, err
	}
	profile := t.def.OAuth
	if profile == nil {
		return out, ErrSetupInvalid
	}
	policy, err := s.ledger.lifecycleAccess(ctx)
	if err != nil {
		return out, err
	}
	if !s.oauthCanAuthorize(t, policy) {
		return out, ErrSetupAuthority
	}
	out.target = t
	out.link, out.stamp, err = linkForTarget(ctx, s.ledger, t)
	if err != nil || !loadSecret {
		return out, err
	}
	app, err := s.ledger.setupSettings(ctx, "app:"+t.appID)
	if err != nil {
		return out, err
	}
	switch value := app.Values[profile.ClientIDField].(type) {
	case string:
		out.client = value
	case float64:
		out.client = strconv.FormatFloat(value, 'f', 0, 64)
	}
	if out.client == "" {
		return out, ErrSetupInvalid
	}
	if profile.ClientSecretField != "" {
		ref := app.Refs[profile.ClientSecretField]
		if ref == "" {
			return out, ErrSetupSecret
		}
		out.secret, err = s.secrets.Get(ctx, ref)
		if err != nil || out.secret == "" {
			return out, ErrSetupSecret
		}
	}
	return out, nil
}

func (s *Setup) markReferenceReady(ctx context.Context, ref string) {
	if err := s.ledger.markSetupReferenceReady(ctx, ref); err != nil && ctx.Err() == nil {
		log.Print("connector credential cleanup will retry")
	}
}

// A new account can complete local setup before it has ever admitted a worker.
func (s *Setup) oauthCanAuthorize(t setupTarget, policy accessPolicy) bool {
	if policy.blocked(t.id, t.record) {
		return false
	}
	if t.record.Enabled {
		return true
	}
	if !t.record.SetupPending || s.home == "" {
		return false
	}
	history, err := readAuthority(s.home)
	return err == nil && history.Connections[t.id].LastEnabled == 0
}
