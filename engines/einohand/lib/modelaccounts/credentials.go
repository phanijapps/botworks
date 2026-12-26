package modelaccounts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"zbot/engine/einohand/lib/providers"
)

// The pinned go-keyring Windows backend caps each value at 2560 bytes.
// ASCII chunks fit below that limit on all supported keyrings.
const (
	chunkSize      = 2048
	maxBundleBytes = 64 << 10
	maxBundleParts = (4*((maxBundleBytes+2)/3) + chunkSize - 1) / chunkSize
	planScope      = "chatgpt.tokens.use.direct"
)

// Credentials is the complete current token set. The caller must never log
// or return it to a browser. All fields remain in protected keyring chunks.
type Credentials struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	IDToken      string    `json:"id_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Scopes       []string  `json:"scopes"`
}

// String redacts the credential set when formatted.
func (Credentials) String() string { return "[protected model-account credentials]" }

// GoString redacts the credential set when formatted with %#v.
func (Credentials) GoString() string { return "[protected model-account credentials]" }

func (c Credentials) planGranted() bool {
	for _, scope := range c.Scopes {
		if scope == planScope {
			return true
		}
	}
	return false
}

type credentialEnvelope struct {
	Provider  string           `json:"provider"`
	AccountID string           `json:"account_id"`
	Identity  VerifiedIdentity `json:"identity"`
	BundleID  string           `json:"bundle_id"`
	Tokens    Credentials      `json:"tokens"`
}

func validCredentials(c Credentials) bool {
	return c.AccessToken != "" && c.IDToken != "" && !c.ExpiresAt.IsZero() &&
		(!c.planGranted() || c.RefreshToken != "")
}

func bundleKey(ref bundleRef, part int) string {
	return fmt.Sprintf("%s:%d", ref.ID, part)
}

func encodeBundle(r Registration, tokens Credentials) (bundleRef, string, error) {
	if !validCredentials(tokens) {
		return bundleRef{}, "", ErrInvalidRegistration
	}
	ref := bundleRef{ID: randomID("bundle-")}
	raw, err := json.Marshal(credentialEnvelope{Provider: r.Provider, AccountID: r.ID, Identity: r.Identity, BundleID: ref.ID, Tokens: tokens})
	if err != nil || len(raw) > maxBundleBytes {
		return bundleRef{}, "", ErrInvalidRegistration
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	ref.Parts = (len(encoded) + chunkSize - 1) / chunkSize
	return ref, encoded, nil
}

func (s *Store) stageBundle(ctx context.Context, r Registration, tokens Credentials) (bundleRef, error) {
	if s.state.bundleCount() >= maxPending {
		s.cleanup(ctx)
	}
	if s.state.bundleCount() >= maxPending {
		return bundleRef{}, ErrRecoveryRequired
	}
	ref, encoded, err := encodeBundle(r, tokens)
	if err != nil {
		return bundleRef{}, err
	}
	// Record the complete cleanup reference before any keyring write.
	next := s.state.clone()
	next.Pending = append(next.Pending, ref)
	if err := s.save(next); err != nil {
		return bundleRef{}, err
	}
	for i := 0; i < ref.Parts; i++ {
		part := encoded[i*chunkSize : min((i+1)*chunkSize, len(encoded))]
		if err := s.secrets.Set(ctx, bundleKey(ref, i), part); err != nil {
			return bundleRef{}, ErrCredentialsUnavailable
		}
	}
	return ref, nil
}

func (s *Store) readBundle(ctx context.Context, account accountRecord) (Credentials, error) {
	if account.Bundle == nil {
		return Credentials{}, ErrNoCredentials
	}
	ref := *account.Bundle
	var encoded strings.Builder
	for i := 0; i < ref.Parts; i++ {
		part, err := s.secrets.Get(ctx, bundleKey(ref, i))
		if err != nil || len(part) == 0 || len(part) > chunkSize || i < ref.Parts-1 && len(part) != chunkSize {
			return Credentials{}, ErrCredentialsUnavailable
		}
		encoded.WriteString(part)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded.String())
	if err != nil || len(raw) > maxBundleBytes {
		return Credentials{}, ErrCredentialsUnavailable
	}
	var envelope credentialEnvelope
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&envelope) != nil || dec.Decode(new(any)) != io.EOF ||
		envelope.Provider != account.Provider || envelope.AccountID != account.ID || envelope.BundleID != ref.ID ||
		!sameIdentity(envelope.Identity, account.Identity) || !validCredentials(envelope.Tokens) ||
		envelope.Tokens.planGranted() != account.PlanGranted {
		return Credentials{}, ErrCredentialsUnavailable
	}
	return envelope.Tokens, nil
}

func removePending(pending []bundleRef, id string) []bundleRef {
	var remaining []bundleRef
	for _, ref := range pending {
		if ref.ID != id {
			remaining = append(remaining, ref)
		}
	}
	return remaining
}

// Recover removes only journaled, unreferenced credential generations. The
// manifest is updated after deletion so a crash can safely retry cleanup.
func (s *Store) Recover(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recoverLocked(ctx)
}

func (s *Store) recoverLocked(ctx context.Context) error {
	if s.faulted {
		return ErrRecoveryRequired
	}
	for _, ref := range s.state.Pending {
		for i := 0; i < ref.Parts; i++ {
			err := s.secrets.Delete(ctx, bundleKey(ref, i))
			if err != nil && !errors.Is(err, providers.ErrSecretNotFound) {
				return ErrCredentialsUnavailable
			}
		}
		next := s.state.clone()
		next.Pending = removePending(next.Pending, ref.ID)
		// Both manifest variants reference the same active credentials. A
		// failed cleanup sync can leave an already-deleted reference to retry.
		if err := s.saveTransition(next, true); err != nil {
			return err
		}
	}
	return nil
}

// Cleanup is best effort after a transition. Durable journal entries survive errors.
func (s *Store) cleanup(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.recoverLocked(ctx); err != nil {
		log.Print("model accounts: credential cleanup remains pending")
	}
}
