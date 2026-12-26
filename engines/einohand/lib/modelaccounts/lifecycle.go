package modelaccounts

import "context"

// ClearCredentials commits removal of the active reference before deleting
// retired chunks. The provider name and account mapping survive sign-out.
func (s *Store) ClearCredentials(ctx context.Context, id string, generation int64) (Registration, error) {
	return s.ClearSession(ctx, id, generation, false)
}

// ClearSession removes the renewable bundle and records unconfirmed revocation.
func (s *Store) ClearSession(ctx context.Context, id string, generation int64, unconfirmed bool) (Registration, error) {
	return s.clearSession(ctx, id, generation, unconfirmed, false)
}

// ExpireCredentials clears confirmed unusable renewable credentials.
func (s *Store) ExpireCredentials(ctx context.Context, id string, generation int64) (Registration, error) {
	return s.clearSession(ctx, id, generation, false, true)
}

func (s *Store) clearSession(ctx context.Context, id string, generation int64, unconfirmed, expired bool) (Registration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.checkedIndex(id, generation)
	if err != nil {
		return Registration{}, err
	}
	old := s.state.Accounts[i]
	if old.Bundle == nil {
		return old.Registration, nil
	}
	defer s.cleanup(ctx)
	r := old.Registration
	r.Generation++
	if r.AdmissionEpoch == 0 {
		r.AdmissionEpoch = 1
	}
	r.AdmissionEpoch++
	r.HasCredentials = false
	r.RevocationUnconfirmed = unconfirmed
	r.ReauthorizationRequired = expired
	r.QuotaPaused = false
	r.Enabled, r.PlanGranted = false, false
	next := s.state.clone()
	next.Accounts[i] = accountRecord{Registration: r}
	next.Pending = append(next.Pending, *old.Bundle)
	if err := s.save(next); err != nil {
		return Registration{}, err
	}
	return r, nil
}

// SetEnabled durably fences prior admissions without rotating credentials.
func (s *Store) SetEnabled(id string, generation int64, enabled bool) (Registration, error) {
	return s.setEnabled(id, generation, enabled, false)
}

// PauseQuota persists the account-wide usage pause.
func (s *Store) PauseQuota(id string, generation int64) (Registration, error) {
	return s.setEnabled(id, generation, false, true)
}

func (s *Store) setEnabled(id string, generation int64, enabled, quotaPaused bool) (Registration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.checkedIndex(id, generation)
	if err != nil {
		return Registration{}, err
	}
	old := s.state.Accounts[i]
	r := old.Registration
	if enabled && (old.Bundle == nil || !r.PlanGranted || r.RevocationUnconfirmed) {
		return Registration{}, ErrNoCredentials
	}
	r.HasCredentials = old.Bundle != nil
	if r.AdmissionEpoch == 0 {
		r.AdmissionEpoch = 1
	}
	r.Generation++
	r.AdmissionEpoch++
	r.Enabled = enabled
	r.QuotaPaused = quotaPaused
	next := s.state.clone()
	next.Accounts[i].Registration = r
	if err := s.save(next); err != nil {
		return Registration{}, err
	}
	return r, nil
}

// BeginDisconnect durably disables the registration before any revoke request.
// A restart can clear an interrupted revoke without re-admitting credentials.
func (s *Store) BeginDisconnect(id string, generation int64) (Registration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.checkedIndex(id, generation)
	if err != nil {
		return Registration{}, err
	}
	old := s.state.Accounts[i]
	r := old.Registration
	r.HasCredentials = old.Bundle != nil
	if old.Bundle == nil {
		return r, nil
	}
	if r.AdmissionEpoch == 0 {
		r.AdmissionEpoch = 1
	}
	r.AdmissionEpoch++
	r.Generation++
	r.Enabled = false
	r.QuotaPaused = false
	r.RevocationUnconfirmed = true
	next := s.state.clone()
	next.Accounts[i].Registration = r
	if err := s.save(next); err != nil {
		return Registration{}, err
	}
	return r, nil
}

// RecoverDisconnects completes local sign-out after an interrupted revoke.
func (s *Store) RecoverDisconnects(ctx context.Context) error {
	for _, r := range s.List() {
		if r.RevocationUnconfirmed && r.HasCredentials {
			if _, err := s.ClearSession(ctx, r.ID, r.Generation, true); err != nil {
				return err
			}
		}
	}
	return nil
}
