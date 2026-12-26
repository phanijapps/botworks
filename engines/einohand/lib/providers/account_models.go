package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

func (c *Client) listAccountModels(ctx context.Context, p Provider) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ctx, token, release, err := p.account.authority.Acquire(ctx, p.account.id, p.account.epoch, "")
	if err != nil {
		return nil, err
	}
	defer release()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, accountOrigin+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := c.AccountHTTP
	if client == nil {
		client = accountHTTPClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &Failure{Reason: ReasonUnreachable, Err: errors.New("ChatGPT model discovery unavailable")}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, accountFailure(p, resp.StatusCode, resp.Body)
	}
	var list struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxModelListBytes+1))
	if err != nil || len(raw) > maxModelListBytes || json.Unmarshal(raw, &list) != nil || list.Models == nil {
		return nil, &Failure{Reason: ReasonMalformed, Err: errors.New("invalid ChatGPT model catalog")}
	}
	out := make([]Model, 0, len(list.Models))
	seen := map[string]bool{}
	fingerprint := Fingerprint(p)
	for _, m := range list.Models {
		if m.Visibility != "list" {
			continue
		}
		if strings.TrimSpace(m.Slug) == "" || len(m.Slug) > 256 || seen[m.Slug] {
			return nil, &Failure{Reason: ReasonMalformed, Err: errors.New("invalid ChatGPT model identifier")}
		}
		seen[m.Slug] = true
		name := m.DisplayName
		if len(name) > 256 {
			name = ""
		}
		out = append(out, Model{ID: m.Slug, DisplayName: name, Tier: "cloud", ProviderFingerprint: fingerprint, ChatCapability: ChatModel, ChatCapabilityFingerprint: fingerprint})
		if len(out) >= maxModels {
			break
		}
	}
	if err := p.CheckAdmission(); err != nil {
		return nil, err
	}
	return out, nil
}

func accountFailure(p Provider, status int, body io.Reader) error {
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	raw, err := io.ReadAll(io.LimitReader(body, 64<<10))
	if err == nil && json.Unmarshal(raw, &failure) == nil {
		return planFailure(p, status, failure.Error.Code)
	}
	return statusFailure(status)
}
func accountQuota(p Provider, status int) error {
	p.account.authority.PauseQuota(p.account.id, p.account.epoch)
	return &Failure{Reason: ReasonRejected, Status: status, Err: errors.New("ChatGPT plan usage limit reached; open ChatGPT usage settings to review it")}
}

func planFailure(p Provider, status int, code string) error {
	if code == "subscription_sharing_usage_limit_exceeded" {
		return accountQuota(p, status)
	}
	var message string
	switch code {
	case "subscription_sharing_user_not_eligible":
		message = "ChatGPT plan usage is unavailable for this account or workspace"
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable":
		message = "ChatGPT plan usage is temporarily unavailable"
	case "subscription_sharing_invalid_user", "chatpass_v2_scope_not_authorized", "chatpass_v2_invalid_authorization_context":
		message = "ChatGPT account authorization was rejected; review account settings"
	case "subscription_sharing_unsupported_capability", "subscription_sharing_route_not_supported":
		message = "The selected model or request capability is unavailable on this ChatGPT plan"
	default:
		return statusFailure(status)
	}
	return &Failure{Reason: ReasonRejected, Status: status, Err: errors.New(message + " (" + code + ")")}
}
