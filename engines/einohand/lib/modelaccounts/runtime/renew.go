package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"zbot/engine/einohand/lib/modelaccounts"
)

const authOrigin = "https://auth.openai.com"
const tokenEndpoint = authOrigin + "/api/accounts/oauth/token"
const revokeEndpoint = authOrigin + "/api/accounts/oauth/revoke"
const resource = "https://api.openai.com/v1"

var errTerminal = errors.New("ChatGPT session must be reauthorized")
var errTemporary = errors.New("ChatGPT session temporarily unavailable")

func authClient() *http.Client {
	return &http.Client{Transport: &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second}, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type tokenReply struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	TokenType    string  `json:"token_type"`
	ExpiresIn    int64   `json:"expires_in"`
	Scope        *string `json:"scope"`
	Error        string  `json:"error"`
}

func (b *Broker) refresh(ctx context.Context, r modelaccounts.Registration, old modelaccounts.Credentials) (modelaccounts.Credentials, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {r.Identity.ClientID}, "refresh_token": {old.RefreshToken}, "resource": {resource}}
	code, raw, err := b.post(ctx, tokenEndpoint, form)
	if err != nil {
		return modelaccounts.Credentials{}, errTemporary
	}
	var reply tokenReply
	if json.Unmarshal(raw, &reply) != nil {
		return modelaccounts.Credentials{}, errTemporary
	}
	if code != http.StatusOK {
		switch reply.Error {
		case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused":
			return modelaccounts.Credentials{}, errTerminal
		}
		return modelaccounts.Credentials{}, errTemporary
	}
	if reply.AccessToken == "" || reply.RefreshToken == "" || !strings.EqualFold(reply.TokenType, "Bearer") || reply.ExpiresIn <= 0 || reply.ExpiresIn > 86400 {
		return modelaccounts.Credentials{}, errTemporary
	}
	old.AccessToken = reply.AccessToken
	old.RefreshToken = reply.RefreshToken
	old.ExpiresAt = time.Now().UTC().Add(time.Duration(reply.ExpiresIn) * time.Second)
	// Keep the previously verified ID token. A refresh does not change identity.
	if reply.Scope != nil {
		old.Scopes = strings.Fields(*reply.Scope)
	}
	return old, nil
}

func (b *Broker) revoke(ctx context.Context, r modelaccounts.Registration, c modelaccounts.Credentials) bool {
	if c.RefreshToken == "" {
		return true
	}
	form := url.Values{"token": {c.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {r.Identity.ClientID}}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		code, _, err := b.post(ctx, revokeEndpoint, form)
		if err == nil && code == http.StatusOK {
			return true
		}
		if err == nil && code < 500 {
			return false
		}
		if attempt == 0 {
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return false
			case <-timer.C:
			}
		}
	}
	return false
}

func (b *Broker) post(ctx context.Context, endpoint string, form url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, errTemporary
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := b.http.Do(req)
	if err != nil {
		return 0, nil, errTemporary
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (256<<10)+1))
	if err != nil || len(raw) > 256<<10 {
		return 0, nil, errTemporary
	}
	return resp.StatusCode, raw, nil
}
