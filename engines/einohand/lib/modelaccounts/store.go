// Package modelaccounts persists ChatGPT account registrations and protected
// token sets. It has no OAuth or inference transport; the daemon owns its
// lifetime under the existing exclusive home lock.
package modelaccounts

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

// Account storage errors contain no credential values.
var (
	ErrInvalidManifest        = errors.New("model accounts: invalid registration manifest")
	ErrManifestUnavailable    = errors.New("model accounts: registration manifest unavailable")
	ErrRecoveryRequired       = errors.New("model accounts: registration recovery required")
	ErrInvalidRegistration    = errors.New("model accounts: invalid registration or credential set")
	ErrRegistrationExists     = errors.New("model accounts: registration already exists")
	ErrRegistrationNotFound   = errors.New("model accounts: registration not found")
	ErrGenerationChanged      = errors.New("model accounts: registration generation changed")
	ErrNoCredentials          = errors.New("model accounts: no credentials")
	ErrCredentialsUnavailable = errors.New("model accounts: protected credentials unavailable")
)

const issuer = "https://auth.openai.com"

// VerifiedIdentity is the already-validated identity supplied by the OAuth
// flow. This store binds registrations to its issuer, subject and issued
// client ID; it does not validate ID-token signatures itself.
type VerifiedIdentity struct {
	Issuer   string `json:"issuer"`
	Subject  string `json:"subject"`
	ClientID string `json:"client_id"`
	Email    string `json:"email,omitempty"`
}

// Registration is nonsecret local metadata. A provider name and opaque
// registration ID remain stable for the lifetime of that registration.
type Registration struct {
	ID                      string           `json:"id"`
	Provider                string           `json:"provider"`
	Label                   string           `json:"label"`
	Identity                VerifiedIdentity `json:"identity"`
	Generation              int64            `json:"generation"`
	Enabled                 bool             `json:"enabled"`
	PlanGranted             bool             `json:"plan_granted"`
	AdmissionEpoch          int64            `json:"admission_epoch,omitempty"`
	ReauthorizationRequired bool             `json:"reauthorization_required,omitempty"`
	QuotaPaused             bool             `json:"quota_paused,omitempty"`
	RevocationUnconfirmed   bool             `json:"revocation_unconfirmed,omitempty"`
	HasCredentials          bool             `json:"-"`
}

// Namespace reserves ordinary provider names while a registration is staged.
type Namespace interface {
	ReserveAccountName(name string) error
	ReleaseAccountName(name string)
	CommitAccountName(name string)
}

// Store is the single owner of the manifest for a locked daemon home.
type Store struct {
	mu        sync.Mutex
	published atomic.Pointer[[]Registration]
	ready     atomic.Bool
	paths     config.Paths
	secrets   providers.SecretStore
	state     manifest
	faulted   bool
	persist   func(config.Paths, manifest) (bool, error)
}

// Open reads registration references without creating files, accessing the
// keyring, or contacting a provider. Call Recover under the daemon home lock
// before admitting account operations.
func Open(paths config.Paths, secrets providers.SecretStore) (*Store, error) {
	if secrets == nil {
		return nil, ErrCredentialsUnavailable
	}
	m, err := readManifest(paths)
	if err != nil {
		return nil, err
	}
	s := &Store{paths: paths, secrets: secrets, state: m, persist: persistManifest}
	s.publish()
	s.ready.Store(true)
	return s, nil
}

// HostID creates the stable, opaque host identifier on explicit enrollment.
func (s *Store) HostID() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.faulted {
		return "", ErrRecoveryRequired
	}
	if s.state.HostID == "" {
		next := s.state.clone()
		next.HostID = newHostID()
		if err := s.save(next); err != nil {
			return "", err
		}
	}
	return s.state.HostID, nil
}

// ReservedProviderNames returns durable registrations, including disconnected
// accounts, so generic providers cannot reuse a historical qualified identity.
func (s *Store) ReservedProviderNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.state.Accounts))
	for _, account := range s.state.Accounts {
		out = append(out, account.Provider)
	}
	return out
}

// List returns local registration metadata without reading any credential.
func (s *Store) List() []Registration {
	snapshot := s.published.Load()
	if snapshot == nil {
		return []Registration{}
	}
	return append([]Registration{}, (*snapshot)...)
}

// Ready reports whether manifest durability has been established.
func (s *Store) Ready() bool { return s.ready.Load() }

func (s *Store) publish() {
	out := make([]Registration, 0, len(s.state.Accounts))
	for _, account := range s.state.Accounts {
		r := account.Registration
		r.HasCredentials = account.Bundle != nil
		if r.AdmissionEpoch == 0 {
			r.AdmissionEpoch = 1
		}
		out = append(out, r)
	}
	s.published.Store(&out)
}

func validText(value string, max int) bool {
	return value != "" && len(value) <= max && utf8.ValidString(value) &&
		strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}

func validLabel(label string) bool { return validText(label, 128) }

func validIdentity(id VerifiedIdentity) bool {
	return id.Issuer == issuer && validText(id.Subject, 256) &&
		validText(id.ClientID, 256) && id.ClientID != "dynamic_agent_client" &&
		(id.Email == "" || validText(id.Email, 320))
}

func sameIdentity(a, b VerifiedIdentity) bool {
	return a.Issuer == b.Issuer && a.Subject == b.Subject && a.ClientID == b.ClientID
}

func (s *Store) save(next manifest) error {
	return s.saveTransition(next, false)
}

func (s *Store) saveTransition(next manifest, cleanupOnly bool) error {
	if s.faulted {
		return ErrRecoveryRequired
	}
	committed, err := s.persist(s.paths, next)
	if committed {
		s.state = next
		s.publish()
	}
	if err != nil {
		if committed && !cleanupOnly {
			// A replaced but unsynced manifest may or may not survive a
			// crash. Preserve both credential generations until restart.
			s.faulted = true
			s.ready.Store(false)
			return ErrRecoveryRequired
		}
		return ErrManifestUnavailable
	}
	return nil
}

func (s *Store) index(id string) int {
	for i, account := range s.state.Accounts {
		if account.ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) checkedIndex(id string, generation int64) (int, error) {
	if s.faulted {
		return -1, ErrRecoveryRequired
	}
	i := s.index(id)
	if i < 0 {
		return -1, ErrRegistrationNotFound
	}
	if generation != s.state.Accounts[i].Generation {
		return -1, ErrGenerationChanged
	}
	return i, nil
}

// Register reserves a provider identity and publishes a registration only
// after its complete credential generation has been staged in the keyring.
func (s *Store) Register(ctx context.Context, ns Namespace, provider, label string, identity VerifiedIdentity, tokens Credentials) (Registration, error) {
	reservation, err := ReserveName(ns, provider)
	if err != nil {
		return Registration{}, err
	}
	return s.RegisterReserved(ctx, reservation, label, identity, tokens, nil)
}

// RegisterReserved consumes the preauthorization name reservation and
// publishes only after staging and passing the attempt's publication gate.
func (s *Store) RegisterReserved(ctx context.Context, reservation *Reservation, label string, identity VerifiedIdentity, tokens Credentials, gate PublicationGate) (Registration, error) {
	if reservation == nil {
		return Registration{}, ErrInvalidRegistration
	}
	reservation.mu.Lock()
	defer reservation.mu.Unlock()
	if !reservation.held {
		return Registration{}, ErrInvalidRegistration
	}
	defer reservation.releaseLocked(false)
	provider := reservation.provider
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.faulted {
		return Registration{}, ErrRecoveryRequired
	}
	if s.state.HostID == "" || !providers.ValidManagedName(provider) ||
		!validLabel(label) || !validIdentity(identity) || !validCredentials(tokens) {
		return Registration{}, ErrInvalidRegistration
	}
	for _, account := range s.state.Accounts {
		if account.Provider == provider || account.Identity.ClientID == identity.ClientID {
			return Registration{}, ErrRegistrationExists
		}
	}
	if len(s.state.Accounts) >= config.MaxProviders {
		return Registration{}, providers.ErrCapacity
	}
	r := Registration{ID: randomID("acct-"), Provider: provider, Label: label, Identity: identity, Generation: 1, AdmissionEpoch: 1, HasCredentials: true, Enabled: tokens.planGranted(), PlanGranted: tokens.planGranted()}
	defer func() {
		if s.index(r.ID) >= 0 {
			reservation.releaseLocked(true)
		}
	}()
	defer s.cleanup(ctx)
	ref, err := s.stageBundle(ctx, r, tokens)
	if err != nil {
		return Registration{}, err
	}
	if ctx.Err() != nil {
		return Registration{}, ErrCredentialsUnavailable
	}
	next := s.state.clone()
	next.Accounts = append(next.Accounts, accountRecord{Registration: r, Bundle: &ref})
	next.Pending = removePending(next.Pending, ref.ID)
	if gate != nil {
		if err := gate(); err != nil {
			return Registration{}, err
		}
	}
	if err := s.save(next); err != nil {
		return Registration{}, err
	}
	return r, nil
}

// ReadCredentials resolves only the exact committed registration generation.
func (s *Store) ReadCredentials(ctx context.Context, id string, generation int64) (Credentials, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.checkedIndex(id, generation)
	if err != nil {
		return Credentials{}, err
	}
	return s.readBundle(ctx, s.state.Accounts[i])
}

// ReplaceCredentials rotates a complete token set while preserving the
// immutable registration identity. An explicit enable transition is owned
// by the later lifecycle service; renewal never silently enables an account.
func (s *Store) ReplaceCredentials(ctx context.Context, id string, generation int64, identity VerifiedIdentity, tokens Credentials) (Registration, error) {
	return s.replaceCredentials(ctx, id, generation, identity, tokens, false, false, nil)
}

// ReauthorizeCredentials commits a verified returning sign-in. Explicit
// consent or reauthorization of a signed-out account may enable plan use.
func (s *Store) ReauthorizeCredentials(ctx context.Context, id string, generation int64, identity VerifiedIdentity, tokens Credentials, enablePlan bool, gate PublicationGate) (Registration, error) {
	return s.replaceCredentials(ctx, id, generation, identity, tokens, true, enablePlan, gate)
}

func (s *Store) replaceCredentials(ctx context.Context, id string, generation int64, identity VerifiedIdentity, tokens Credentials, reauthorize, enablePlan bool, gate PublicationGate) (Registration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.checkedIndex(id, generation)
	if err != nil {
		return Registration{}, err
	}
	old := s.state.Accounts[i]
	if !validIdentity(identity) || !sameIdentity(old.Identity, identity) || !validCredentials(tokens) {
		return Registration{}, ErrInvalidRegistration
	}
	r := old.Registration
	r.Generation++
	if r.AdmissionEpoch == 0 {
		r.AdmissionEpoch = 1
	}
	if reauthorize {
		r.AdmissionEpoch++
		r.RevocationUnconfirmed = false
		r.QuotaPaused = false
		r.ReauthorizationRequired = false
	}
	r.HasCredentials = true
	r.Identity = identity
	r.PlanGranted = tokens.planGranted()
	r.Enabled = (r.Enabled || enablePlan || (reauthorize && old.Bundle == nil)) && r.PlanGranted
	defer s.cleanup(ctx)
	ref, err := s.stageBundle(ctx, r, tokens)
	if err != nil {
		return Registration{}, err
	}
	if ctx.Err() != nil {
		return Registration{}, ErrCredentialsUnavailable
	}
	next := s.state.clone()
	next.Accounts[i] = accountRecord{Registration: r, Bundle: &ref}
	next.Pending = removePending(next.Pending, ref.ID)
	if old.Bundle != nil {
		next.Pending = append(next.Pending, *old.Bundle)
	}
	if gate != nil {
		if err := gate(); err != nil {
			return Registration{}, err
		}
	}
	if err := s.save(next); err != nil {
		return Registration{}, err
	}
	return r, nil
}
