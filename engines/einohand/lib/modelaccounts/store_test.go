package modelaccounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
)

type fakeSecrets struct {
	values     map[string]string
	sets       int
	failSet    int
	failDelete bool
}

func (f *fakeSecrets) Set(_ context.Context, key, value string) error {
	f.sets++
	if f.sets == f.failSet || len(value) > 2560 {
		return errors.New("keyring write failed")
	}
	f.values[key] = value
	return nil
}
func (f *fakeSecrets) Get(_ context.Context, key string) (string, error) {
	v, ok := f.values[key]
	if !ok {
		return "", providers.ErrSecretNotFound
	}
	return v, nil
}
func (f *fakeSecrets) Delete(_ context.Context, key string) error {
	if f.failDelete {
		return errors.New("keyring delete failed")
	}
	delete(f.values, key)
	return nil
}

type fakeNamespace map[string]bool

func (n fakeNamespace) ReserveAccountName(name string) error {
	if _, ok := n[name]; ok {
		return providers.ErrNameExists
	}
	n[name] = false
	return nil
}
func (n fakeNamespace) ReleaseAccountName(name string) {
	if !n[name] {
		delete(n, name)
	}
}
func (n fakeNamespace) CommitAccountName(name string) { n[name] = true }

func setupStore(t *testing.T) (*Store, *fakeSecrets, fakeNamespace) {
	t.Helper()
	paths := config.NewPaths(t.TempDir())
	f := &fakeSecrets{values: map[string]string{}}
	s, err := Open(paths, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths.ChatGPTAccountDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("passive open touched disk: %v", err)
	}
	if _, err = s.HostID(); err != nil {
		t.Fatal(err)
	}
	return s, f, fakeNamespace{}
}
func identity(client string) VerifiedIdentity {
	return VerifiedIdentity{Issuer: issuer, Subject: "subject", ClientID: client, Email: "same@example.test"}
}
func tokens(marker string) Credentials {
	return Credentials{AccessToken: strings.Repeat(marker, 3000), RefreshToken: "refresh-" + marker, IDToken: "id-" + marker, ExpiresAt: time.Now().Add(time.Hour).UTC(), Scopes: []string{planScope}}
}
func register(t *testing.T, s *Store, n fakeNamespace, name string) Registration {
	t.Helper()
	r, err := s.Register(t.Context(), n, name, name, identity(name), tokens(name))
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func reopen(t *testing.T, s *Store, f *fakeSecrets) *Store {
	t.Helper()
	next, err := Open(s.paths, f)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func TestRegistrationIsolationAndRotation(t *testing.T) {
	s, f, n := setupStore(t)
	a := register(t, s, n, "first")
	b := register(t, s, n, "second")
	if a.ID == b.ID || a.Identity.Email != b.Identity.Email || !n[a.Provider] || !n[b.Provider] {
		t.Fatal("registration identity or reservation lost")
	}
	oldHost, _ := s.HostID()
	s = reopen(t, s, f)
	host, _ := s.HostID()
	if host != oldHost {
		t.Fatal("host ID changed")
	}
	got, err := s.ReadCredentials(t.Context(), a.ID, a.Generation)
	if err != nil || got.RefreshToken != "refresh-first" {
		t.Fatal("first account credential missing")
	}
	if strings.Contains(fmt.Sprintf("%v %#v", got, got), "refresh-first") {
		t.Fatal("credential formatting leaks")
	}
	if _, err := s.ReplaceCredentials(t.Context(), a.ID, a.Generation, b.Identity, tokens("next")); !errors.Is(err, ErrInvalidRegistration) {
		t.Fatal("permitted cross-account replacement")
	}
	for i := 0; i < maxPending+2; i++ {
		a, err = s.ReplaceCredentials(t.Context(), a.ID, a.Generation, a.Identity, tokens("next"))
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(s.state.Pending) != 0 {
		t.Fatal("rotation leaked cleanup refs")
	}
	if _, err := s.ReadCredentials(t.Context(), a.ID, 1); !errors.Is(err, ErrGenerationChanged) {
		t.Fatal("stale generation accepted")
	}
	a, err = s.ClearCredentials(t.Context(), a.ID, a.Generation)
	if err != nil || a.Enabled || a.PlanGranted {
		t.Fatal("clear failed", err)
	}
	if _, err := s.ReadCredentials(t.Context(), a.ID, a.Generation); !errors.Is(err, ErrNoCredentials) {
		t.Fatal("cleared credentials still readable")
	}
	got, err = s.ReadCredentials(t.Context(), b.ID, b.Generation)
	if err != nil || got.RefreshToken != "refresh-second" {
		t.Fatal("other account disturbed")
	}
	body, err := os.ReadFile(filepath.Join(s.paths.ChatGPTAccountDir(), manifestName))
	if err != nil || strings.Contains(string(body), "refresh-") || strings.Contains(string(body), "access_token") {
		t.Fatal("manifest contains credential material")
	}
	if len(s.ReservedProviderNames()) != 2 {
		t.Fatal("historical identity lost")
	}
}

func TestInterruptedWritesRecover(t *testing.T) {
	s, f, n := setupStore(t)
	f.failSet = 2
	f.failDelete = true
	if _, err := s.Register(t.Context(), n, "first", "First", identity("first"), tokens("first")); !errors.Is(err, ErrCredentialsUnavailable) {
		t.Fatal(err)
	}
	if len(s.List()) != 0 || len(n) != 0 || len(s.state.Pending) != 1 {
		t.Fatal("partial registration published")
	}
	s = reopen(t, s, f)
	f.failDelete = false
	if err := s.Recover(t.Context()); err != nil || len(f.values) != 0 {
		t.Fatal("partial write not cleaned", err)
	}
	a := register(t, s, n, "first")
	original := s.persist
	calls := 0
	f.failDelete = true
	s.persist = func(p config.Paths, m manifest) (bool, error) {
		calls++
		if calls == 2 {
			return false, errors.New("injected pre-commit crash")
		}
		return original(p, m)
	}
	if _, err := s.ReplaceCredentials(t.Context(), a.ID, a.Generation, a.Identity, tokens("next")); !errors.Is(err, ErrManifestUnavailable) {
		t.Fatal(err)
	}
	s = reopen(t, s, f)
	f.failDelete = false
	if err := s.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := s.ReadCredentials(t.Context(), a.ID, a.Generation)
	if err != nil || got.RefreshToken != "refresh-first" {
		t.Fatal("old bundle lost")
	}
	calls = 0
	s.persist = func(p config.Paths, m manifest) (bool, error) {
		calls++
		committed, err := original(p, m)
		if calls == 2 && err == nil {
			return committed, errors.New("injected post-rename failure")
		}
		return committed, err
	}
	if _, err := s.ReplaceCredentials(t.Context(), a.ID, a.Generation, a.Identity, tokens("next")); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal(err)
	}
	if _, err := s.ReadCredentials(t.Context(), a.ID, a.Generation+1); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal("uncertain commit not fenced")
	}
	s = reopen(t, s, f)
	if err := s.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err = s.ReadCredentials(t.Context(), a.ID, a.Generation+1)
	if err != nil || got.RefreshToken != "refresh-next" {
		t.Fatal("committed bundle lost")
	}
}

func TestClearWithFullCleanupJournal(t *testing.T) {
	s, f, n := setupStore(t)
	a := register(t, s, n, "first")
	f.failDelete = true
	for i := 1; i < maxPending; i++ {
		var err error
		a, err = s.ReplaceCredentials(t.Context(), a.ID, a.Generation, a.Identity, tokens("x"))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ReplaceCredentials(t.Context(), a.ID, a.Generation, a.Identity, tokens("x")); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal("capacity fence missing", err)
	}
	a, err := s.ClearCredentials(t.Context(), a.ID, a.Generation)
	if err != nil || a.Enabled {
		t.Fatal("sign-out blocked", err)
	}
	f.failDelete = false
	if err := s.Recover(t.Context()); err != nil || len(f.values) != 0 {
		t.Fatal("cleanup failed", err)
	}
}

func TestCleanupSyncFailurePreservesLiveCredentials(t *testing.T) {
	s, f, n := setupStore(t)
	a := register(t, s, n, "first")
	original := s.persist
	calls := 0
	s.persist = func(p config.Paths, m manifest) (bool, error) {
		calls++
		committed, err := original(p, m)
		if calls == 3 && err == nil {
			return committed, errors.New("cleanup sync failed")
		}
		return committed, err
	}
	a, err := s.ReplaceCredentials(t.Context(), a.ID, a.Generation, a.Identity, tokens("next"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.ReadCredentials(t.Context(), a.ID, a.Generation); err != nil || got.RefreshToken != "refresh-next" {
		t.Fatal("live credentials fenced by cleanup", err)
	}
	s = reopen(t, s, f)
	if err := s.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadCredentials(t.Context(), a.ID, a.Generation); err != nil {
		t.Fatal(err)
	}
}

func TestManifestRejectsSymlinkAndConflictingReferences(t *testing.T) {
	s, f, n := setupStore(t)
	register(t, s, n, "first")
	broken := s.state.clone()
	broken.Pending = append(broken.Pending, *broken.Accounts[0].Bundle)
	if !errors.Is(broken.validate(), ErrInvalidManifest) {
		t.Fatal("active bundle may be deleted by recovery")
	}
	path := filepath.Join(s.paths.ChatGPTAccountDir(), manifestName)
	moved := filepath.Join(s.paths.ChatGPTAccountDir(), "moved.json")
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(s.paths, f); !errors.Is(err, ErrInvalidManifest) {
		t.Fatal("manifest symlink accepted", err)
	}
}
