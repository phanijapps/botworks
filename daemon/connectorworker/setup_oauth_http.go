package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

type oauthTokens struct {
	Access  string  `json:"access_token"`
	Refresh string  `json:"refresh_token"`
	Type    string  `json:"token_type"`
	Life    int64   `json:"expires_in"`
	Scope   *string `json:"scope,omitempty"`
	expires int64
}

type oauthContext struct {
	target                setupTarget
	stamp, client, secret string
	link                  accountLink
}

var errProviderInvalidGrant = errors.New("provider rejected the stored grant")

func (s *Setup) exchange(ctx context.Context, cfg oauthContext, flow string, form url.Values, fallbackScopes []string) (oauthTokens, []string, error) {
	profile := cfg.target.def.OAuth
	if cfg.secret == "" {
		form.Set("client_id", cfg.client)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, profile.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return oauthTokens{}, nil, ErrSetupProvider
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cfg.secret != "" {
		req.SetBasicAuth(url.QueryEscape(cfg.client), url.QueryEscape(cfg.secret))
	}
	// Each check is the local authorization cutoff for one network step.
	// An already-authorized step can finish while a later cutoff is applied.
	if err := s.verifyOAuthCurrent(ctx, cfg, flow); err != nil {
		return oauthTokens{}, nil, err
	}
	var token oauthTokens
	status, raw := s.providerResponse(req)
	if status == http.StatusBadRequest {
		var failure struct {
			Code string `json:"error"`
		}
		if decodeOAuthResponse(raw, &failure) && failure.Code == "invalid_grant" {
			return oauthTokens{}, nil, errProviderInvalidGrant
		}
	}
	if status != http.StatusOK || !decodeOAuthResponse(raw, &token) || !safeOAuthToken(token.Access) ||
		token.Refresh != "" && !safeOAuthToken(token.Refresh) || !strings.EqualFold(token.Type, "Bearer") ||
		token.Life <= 0 || token.Life > 30*24*int64(time.Hour/time.Second) {
		return oauthTokens{}, nil, ErrSetupProvider
	}
	token.expires = s.ledger.clockMillis() + token.Life*time.Second.Milliseconds()
	granted := append([]string{}, fallbackScopes...)
	if token.Scope != nil {
		granted = []string{}
		if *token.Scope != "" {
			granted = strings.Split(*token.Scope, " ")
			for _, item := range granted {
				if !oauthScope.MatchString(item) {
					return oauthTokens{}, nil, ErrSetupProvider
				}
			}
		}
	}
	if !includesScopes(profile.Scopes, granted) || !includesScopes(fallbackScopes, granted) {
		return oauthTokens{}, nil, ErrSetupProvider
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, profile.AccountURL, nil)
	if err != nil {
		return oauthTokens{}, nil, ErrSetupProvider
	}
	req.Header.Set("Authorization", "Bearer "+token.Access)
	if err := s.verifyOAuthCurrent(ctx, cfg, flow); err != nil {
		return oauthTokens{}, nil, err
	}
	var account struct {
		ID string `json:"id"`
	}
	status, raw = s.providerResponse(req)
	if status != http.StatusOK || !decodeOAuthResponse(raw, &account) {
		return oauthTokens{}, nil, ErrSetupProvider
	}
	if account.ID != cfg.target.record.ExpectedAccount {
		return oauthTokens{}, nil, ErrSetupAuthority
	}
	return token, granted, nil
}

func safeOAuthToken(v string) bool {
	if v == "" || len(v) > 8192 {
		return false
	}
	for _, c := range v {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

func (s *Setup) providerResponse(req *http.Request) (int, []byte) {
	req.Header.Set("Accept", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return 0, nil
	}
	defer res.Body.Close()
	const capBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, capBytes+1))
	if err != nil || len(data) > capBytes {
		return 0, nil
	}
	return res.StatusCode, data
}

func decodeOAuthResponse(raw []byte, dst any) bool {
	if checkDocument(raw, true) != nil || !validUnicodeEscapes(raw) {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	shape := reflect.TypeOf(dst).Elem()
	for name := range fields {
		for i := range shape.NumField() {
			canonical, _, _ := strings.Cut(shape.Field(i).Tag.Get("json"), ",")
			if name != canonical && strings.EqualFold(name, canonical) {
				return false
			}
		}
	}
	return json.Unmarshal(raw, dst) == nil
}
