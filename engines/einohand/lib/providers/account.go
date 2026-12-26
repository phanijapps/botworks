package providers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"zbot/engine/einohand/lib/config"
)

const accountOrigin = "https://api.openai.com/v1"

// AccountAuthority is the per-request authorization seam. The implementation
// binds the lease to an immutable registration and admission epoch.
type AccountAuthority interface {
	Available(id string, epoch int64) bool
	Acquire(context.Context, string, int64, string) (context.Context, string, func(), error)
	PauseQuota(id string, epoch int64)
	ModelAllowed(id string, epoch int64, model string) bool
	PublishCatalog(id string, epoch int64, publish func()) error
}
type accountBinding struct {
	id        string
	epoch     int64
	authority AccountAuthority
}

// NewAccountProvider creates the sole admitted account-backed provider shape.
func NewAccountProvider(name, id string, epoch int64, authority AccountAuthority) Provider {
	return Provider{Name: name, Type: config.ProviderTypeChatGPTPlan, Origin: OriginAccount, BaseURL: accountOrigin, Locality: "cloud", account: &accountBinding{id: id, epoch: epoch, authority: authority}}
}

// AccountID returns the opaque registration ID, when present.
func (p Provider) AccountID() string {
	if p.account == nil {
		return ""
	}
	return p.account.id
}
func (p Provider) accountFingerprint() string {
	if p.account == nil {
		return ""
	}
	return p.account.id + "\x00" + strconv.FormatInt(p.account.epoch, 10)
}

// AccountProviders attaches the daemon-owned account source. Listing it must
// remain passive and never resolve credentials or contact upstream.
func (s *Store) AccountProviders(source func() []Provider) { s.accountSource.Store(&source) }
func (s *Store) accounts() []Provider {
	source := s.accountSource.Load()
	if source == nil {
		return nil
	}
	return (*source)()
}
func (s *Store) accountLookup(name string) (Provider, bool) {
	for _, p := range s.accounts() {
		if p.Name == name && p.CheckAdmission() == nil {
			return p, true
		}
	}
	return Provider{}, false
}

func accountHTTPClient() *http.Client {
	return &http.Client{Transport: &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// List returns the merged provider set in declaration order.
func (s *Store) List() []Provider {
	list := s.snap.Load().List()
	for _, p := range s.accounts() {
		if p.CheckAdmission() == nil {
			list = append(list, p)
		}
	}
	return list
}

// Lookup resolves one provider by name.
func (s *Store) Lookup(name string) (Provider, error) {
	if p, ok := s.accountLookup(name); ok {
		return p, nil
	}
	if s.IsAccountName(name) {
		return Provider{}, ErrChatGPTProviderNotReady
	}
	return s.snap.Load().Lookup(name)
}

// ResolvedLookup resolves a provider AND its request credential as one
// operation serialized against mutations: a delete or rename that starts
// after this call cannot strip the credential from an in-flight request
// (P1 review finding). The outbound HTTP call happens outside the lock.
func (s *Store) ResolvedLookup(ctx context.Context, name string) (Provider, string, error) {
	if p, ok := s.accountLookup(name); ok {
		return p, "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.snap.Load().Lookup(name)
	if err != nil {
		if s.reservedAccounts[name] {
			return Provider{}, "", ErrChatGPTProviderNotReady
		}
		return Provider{}, "", err
	}
	token, err := ResolveCredential(ctx, p, s.secrets)
	if err != nil {
		return p, "", err
	}
	return p, token, nil
}

// WithResolvedProvider keeps endpoint, locality and credentials stable for a
// bounded operation. Its callback must not call methods that acquire s.mu.
func (s *Store) WithResolvedProvider(ctx context.Context, name string, fn func(Provider, string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.snap.Load().Lookup(name)
	if err != nil {
		return err
	}
	token, err := ResolveCredential(ctx, p, s.secrets)
	if err != nil {
		return err
	}
	return fn(p, token)
}

// CheckModelAdmission refuses an account model absent from the current catalog.
func (p Provider) CheckModelAdmission(model string) error {
	if err := p.CheckAdmission(); err != nil {
		return err
	}
	if p.account != nil && !p.account.authority.ModelAllowed(p.account.id, p.account.epoch, model) {
		return ErrChatGPTProviderNotReady
	}
	return nil
}

// PublishModels linearizes a discovered account catalog against lifecycle changes.
func (p Provider) PublishModels(publish func()) error {
	if p.account == nil {
		publish()
		return nil
	}
	return p.account.authority.PublishCatalog(p.account.id, p.account.epoch, publish)
}

// PublishDiscovery reconciles the original provider identity before committing a catalog.
func (s *Store) PublishDiscovery(p Provider, publish func()) error {
	if p.IsAccountBacked() {
		return p.PublishModels(publish)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.snap.Load().Lookup(p.Name)
	if err != nil || current.IsAccountBacked() || Fingerprint(current) != Fingerprint(p) {
		return ErrUnknownProvider
	}
	publish()
	return nil
}
