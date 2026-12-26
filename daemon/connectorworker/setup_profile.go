package connectorworker

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"slices"

	api "zbot/daemon/server/apigen/worker"
)

type oauthProfile struct {
	AuthorizationURL  string                                    `json:"authorization_url"`
	TokenURL          string                                    `json:"token_url"`
	AccountURL        string                                    `json:"account_url"`
	RedirectURL       string                                    `json:"redirect_url"`
	ClientIDField     string                                    `json:"client_id_field"`
	ClientSecretField string                                    `json:"client_secret_field,omitempty"`
	Scopes            []string                                  `json:"scopes"`
	EventScopes       map[api.ConnectorWorkerEventType][]string `json:"event_scopes"`
	JobScopes         map[api.ConnectorWorkerJobKind][]string   `json:"job_scopes"`
}

var oauthScope = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,128}$`)

func syntheticURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err == nil && u != nil && u.User == nil && u.Fragment == "" && u.RawQuery == "" && !u.ForceQuery &&
		(u.Scheme == "http" || u.Scheme == "https") && u.Port() != "" {
		ip, err := netip.ParseAddr(u.Hostname())
		if err == nil && ip.IsLoopback() && ip.Zone() == "" {
			return u, nil
		}
	}
	return nil, errors.New("invalid synthetic loopback URL")
}

func (p oauthProfile) valid(fields []setupField) bool {
	for _, raw := range []string{p.AuthorizationURL, p.TokenURL, p.AccountURL, p.RedirectURL} {
		if _, err := syntheticURL(raw); err != nil {
			return false
		}
	}
	if (!hasSetupField(fields, p.ClientIDField, "app", "text") && !hasSetupField(fields, p.ClientIDField, "app", "integer")) ||
		p.ClientSecretField != "" && !hasSetupField(fields, p.ClientSecretField, "app", "secret_reference") ||
		len(p.Scopes) == 0 || len(p.Scopes) > 32 {
		return false
	}
	for i, name := range p.Scopes {
		if !oauthScope.MatchString(name) || slices.Contains(p.Scopes[:i], name) {
			return false
		}
	}
	for k, needs := range p.EventScopes {
		if !k.Valid() || !includesScopes(p.Scopes, needs) {
			return false
		}
	}
	for k, needs := range p.JobScopes {
		if !k.Valid() || !includesScopes(p.Scopes, needs) {
			return false
		}
	}
	return true
}

func hasSetupField(fields []setupField, name, scope, kind string) bool {
	return slices.ContainsFunc(fields, func(f setupField) bool { return f.Key == name && f.Scope == scope && f.Kind == kind })
}

func includesScopes(granted, required []string) bool {
	for _, scope := range required {
		if !slices.Contains(granted, scope) {
			return false
		}
	}
	return true
}

func consentGrants(record connection, profile *oauthProfile, granted []string) api.ConnectorWorkerCapabilities {
	out := api.ConnectorWorkerCapabilities{EventTypes: []api.ConnectorWorkerEventType{}, JobKinds: []api.ConnectorWorkerJobKind{}}
	if granted == nil {
		return out
	}
	for _, kind := range record.Grants.EventTypes {
		if needs, ok := profile.EventScopes[kind]; ok && includesScopes(granted, needs) {
			out.EventTypes = append(out.EventTypes, kind)
		}
	}
	for _, kind := range record.Grants.JobKinds {
		if needs, ok := profile.JobScopes[kind]; ok && includesScopes(granted, needs) {
			out.JobKinds = append(out.JobKinds, kind)
		}
	}
	return out
}
