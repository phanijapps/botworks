package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"zbot/engine/einohand/lib/modelaccounts"
)

const (
	issuer        = "https://auth.openai.com"
	authorizeURL  = issuer + "/api/accounts/authorize"
	tokenURL      = issuer + "/api/accounts/oauth/token"
	jwksURL       = issuer + "/.well-known/jwks.json"
	resource      = "https://api.openai.com/v1"
	initialClient = "dynamic_agent_client"
	scope         = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
	callbackPath  = "/auth/callback"
	maxResponse   = 256 << 10
)

var (
	errExchange            = errors.New("ChatGPT token exchange failed")
	errIdentity            = errors.New("ChatGPT identity verification failed")
	errIdentityUnavailable = errors.New("ChatGPT identity keys unavailable")
	errInvalidGrant        = errors.New("ChatGPT authorization code invalid")
)

func randomValue() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func authorizationURL(a *attempt, host, app string) string {
	digest := sha256.Sum256([]byte(a.verifier))
	query := url.Values{
		"client_id": {a.clientID}, "ext_agent_host_id": {host}, "response_type": {"code"},
		"redirect_uri": {a.redirect}, "scope": {scope}, "resource": {resource},
		"state": {a.state}, "nonce": {a.nonce}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])},
	}
	if a.clientID == initialClient {
		query.Set("agent_name_hint", app)
	}
	// Hints are optional. Omit them so the host launcher never receives retained tokens or email.
	if a.request.Mode == EnablePlan {
		query.Set("prompt", "consent")
	}
	return authorizeURL + "?" + query.Encode()
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

func exchange(ctx context.Context, client *http.Client, a *attempt, code, clientID string) (modelaccounts.Credentials, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code}, "code_verifier": {a.verifier}, "redirect_uri": {a.redirect}, "resource": {resource}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return modelaccounts.Credentials{}, errExchange
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var reply tokenResponse
	if err := readJSON(client, req, &reply); err != nil {
		return modelaccounts.Credentials{}, err
	}
	if reply.AccessToken == "" || reply.IDToken == "" || !strings.EqualFold(reply.TokenType, "Bearer") || reply.ExpiresIn <= 0 || reply.ExpiresIn > int64((365*24*time.Hour)/time.Second) {
		return modelaccounts.Credentials{}, errExchange
	}
	tokens := modelaccounts.Credentials{AccessToken: reply.AccessToken, RefreshToken: reply.RefreshToken, IDToken: reply.IDToken, ExpiresAt: time.Now().UTC().Add(time.Duration(reply.ExpiresIn) * time.Second), Scopes: strings.Fields(reply.Scope)}
	return tokens, nil
}

// readJSON discards upstream errors and bodies. A redirect must never carry
// code, credentials, or authorization context to another origin.
func readJSON(client *http.Client, req *http.Request, result any) error {
	resp, err := client.Do(req)
	if err != nil {
		return errExchange
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse {
		return errExchange
	}
	if resp.StatusCode != http.StatusOK {
		if req.URL.String() == tokenURL && resp.StatusCode == http.StatusBadRequest {
			var failure struct {
				Code string `json:"error"`
			}
			if json.Unmarshal(raw, &failure) == nil && failure.Code == "invalid_grant" {
				return errInvalidGrant
			}
		}
		return errExchange
	}
	if json.Unmarshal(raw, result) != nil {
		return errExchange
	}
	return nil
}

func newHTTPClient(transport http.RoundTripper) *http.Client {
	if transport == nil {
		transport = &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 10 * time.Second}
	}
	return &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
