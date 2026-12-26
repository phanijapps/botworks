// Package providers resolves configured model providers (from config.yaml
// and the managed config/providers/ directory), performs OpenAI-compatible
// model discovery against them, and — via Store — manages the provider
// lifecycle (create/edit/delete with OS-keyring credentials). It sits
// beside shards/engine/config in the dependency graph and never imports the
// HTTP server or any client code.
//
// Credentials are referenced by environment-variable name or the OS
// keyring; values live only in memory for request or status use and are
// never stored under ~/.zbot/, returned, or logged.
package providers

import (
	"errors"
	"fmt"

	"zbot/engine/einohand/lib/config"
)

// ErrUnknownProvider reports a name that is not present in the configured
// provider list. It is distinct from any connection or authentication
// failure so callers can map it to a different contract status.
var ErrUnknownProvider = errors.New("providers: unknown provider")

// ErrChatGPTProviderNotReady fences the reserved account-backed connection kind.
var ErrChatGPTProviderNotReady = errors.New("providers: ChatGPT account connections are not available yet")

// Origin says where a provider is declared.
type Origin string

const (
	// OriginConfig — hand-authored in config.yaml (read-only via API).
	OriginConfig Origin = "config"
	// OriginFile — daemon-managed under config/providers/ (CRUD-able).
	OriginFile Origin = "file"
	// OriginAccount — reserved for daemon-managed account registrations.
	OriginAccount Origin = "account"
)

// CredentialKind mirrors the contract's credential reference on a
// provider listing: none, env (api_key_env), or keyring (api_key marker).
type CredentialKind string

const (
	// CredentialNone — CredentialKind values — how a provider references its credential.
	CredentialNone CredentialKind = "none"
	// CredentialEnv — one of the CredentialKind values.
	CredentialEnv CredentialKind = "env"
	// CredentialKeyring — one of the CredentialKind values.
	CredentialKeyring CredentialKind = "keyring"
	// CredentialOAuth is a read-only account credential reference, never a generic mutation input.
	CredentialOAuth CredentialKind = "oauth"
)

// Provider is one resolved provider entry. CredentialKind() says how its
// credential is referenced; the value is resolved per request.
type Provider struct {
	Name       string
	Type       string
	BaseURL    string
	Locality   string // Operator-declared fallback when model metadata is unknown.
	APIKeyEnv  string // env-var NAME when CredentialKind() == env
	UseKeyring bool   // api_key: keyring marker (file origin only)
	Origin     Origin
	// Catalog is the operator's `catalog:` declaration — the model-metadata
	// catalog vendor this provider's models qualify against first. Carried,
	// never validated here: whether the vendor exists is asked of the
	// active snapshot where it is known. Not part of Fingerprint.
	Catalog string
	account *accountBinding
}

// CredentialKind reports how this provider references a credential.
func (p Provider) CredentialKind() CredentialKind {
	switch {
	case p.IsAccountBacked():
		return CredentialOAuth
	case p.APIKeyEnv != "":
		return CredentialEnv
	case p.UseKeyring:
		return CredentialKeyring
	default:
		return CredentialNone
	}
}

// IsAccountBacked identifies the account credential family independently of readiness.
func (p Provider) IsAccountBacked() bool {
	return p.Type == config.ProviderTypeChatGPTPlan || p.Origin == OriginAccount
}

// CheckAdmission blocks the reserved account connection kind at every existing
// inference and credential entry point until the account runtime is ready.
func (p Provider) CheckAdmission() error {
	if p.IsAccountBacked() {
		if p.account == nil || p.account.authority == nil || p.Type != config.ProviderTypeChatGPTPlan || p.Origin != OriginAccount || p.BaseURL != accountOrigin || p.Locality != "cloud" || p.APIKeyEnv != "" || p.UseKeyring || !p.account.authority.Available(p.account.id, p.account.epoch) {
			return ErrChatGPTProviderNotReady
		}
	}
	return nil
}

// validCatalogName accepts a catalog vendor id — or an empty string,
// which clears the declaration. Whether the vendor exists is a question
// for the active snapshot, never for the store.
func validCatalogName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			if i == 0 && (r == '.' || r == '_' || r == '-') {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Set is an immutable resolved provider list, addressable by name.
type Set struct {
	byName map[string]Provider
	names  []string
}

// New builds a Set from the strictly-validated config list. Validation
// happened at config load, so New cannot fail; it is defensive only.
func New(list []config.ProviderConfig) *Set {
	s := &Set{byName: make(map[string]Provider, len(list))}
	for _, p := range list {
		entry := Provider{Name: p.Name, Type: p.Type, BaseURL: p.BaseURL, Locality: p.Locality, APIKeyEnv: p.APIKeyEnv, Origin: OriginConfig, Catalog: p.Catalog}
		if p.LocalityEndpoint != Fingerprint(entry) {
			entry.Locality = ""
		}
		s.byName[p.Name] = entry
		s.names = append(s.names, p.Name)
	}
	return s
}

// Lookup resolves a provider by its configured name.
func (s *Set) Lookup(name string) (Provider, error) {
	p, ok := s.byName[name]
	if !ok || p.CheckAdmission() != nil {
		return Provider{}, fmt.Errorf("%w: %q", ErrUnknownProvider, name)
	}
	return p, nil
}

// List returns every configured provider in declaration order.
func (s *Set) List() []Provider {
	out := make([]Provider, 0, len(s.names))
	for _, name := range s.names {
		p := s.byName[name]
		if p.CheckAdmission() == nil {
			out = append(out, p)
		}
	}
	return out
}
