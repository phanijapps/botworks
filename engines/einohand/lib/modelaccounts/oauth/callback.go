package oauth

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"zbot/engine/einohand/lib/modelaccounts"
)

func safeText(v string, limit int) bool {
	return v != "" && len(v) <= limit && utf8.ValidString(v) && strings.TrimSpace(v) == v && strings.IndexFunc(v, unicode.IsControl) < 0
}

func callbackReply(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	// Client disconnects do not affect the recorded attempt outcome.
	if _, err := w.Write([]byte(message)); err != nil {
		return
	}
}

func uniqueParameters(q url.Values) bool {
	for _, key := range []string{"state", "code", "error", "client_id", "iss"} {
		if len(q[key]) > 1 {
			return false
		}
	}
	return true
}

func (s *Service) callback(a *attempt, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.Host != a.host || r.URL.Path != callbackPath || r.URL.EscapedPath() != callbackPath || len(r.URL.RawQuery) > 16<<10 {
		callbackReply(w, http.StatusBadRequest, "Invalid authorization callback.")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !uniqueParameters(q) || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(a.state)) != 1 {
		callbackReply(w, http.StatusBadRequest, "Invalid authorization callback.")
		return
	}
	s.mu.Lock()
	if s.current != a || a.claimed || a.ctx.Err() != nil {
		s.mu.Unlock()
		callbackReply(w, http.StatusGone, "This authorization attempt is no longer active.")
		return
	}
	a.claimed = true
	if q.Has("iss") && q.Get("iss") != issuer {
		s.finishLocked(a, Failed, nil)
		s.mu.Unlock()
		callbackReply(w, http.StatusBadRequest, "Authorization could not be verified.")
		return
	}
	if q.Has("error") {
		state := Failed
		if q.Get("error") == "access_denied" {
			state = Denied
		}
		s.finishLocked(a, state, nil)
		s.mu.Unlock()
		callbackReply(w, http.StatusOK, "Authorization was not completed. Return to the app.")
		return
	}
	clientID := q.Get("client_id")
	if a.clientID != initialClient && !q.Has("client_id") {
		clientID = a.clientID
	}
	code := q.Get("code")
	if !safeText(clientID, 256) || clientID == initialClient || !safeText(code, 8192) || (a.clientID != initialClient && clientID != a.clientID) {
		s.finishLocked(a, Failed, nil)
		s.mu.Unlock()
		callbackReply(w, http.StatusBadRequest, "Authorization could not be verified.")
		return
	}
	s.mu.Unlock()
	tokens, err := exchange(a.ctx, s.client, a, code, clientID)
	if err != nil {
		if errors.Is(err, errInvalidGrant) {
			if s.retryGrant(a, clientID) {
				callbackReply(w, http.StatusOK, "The authorization code expired. Continue in the new browser tab.")
				return
			}
			s.failRetry(a, w, clientID, a.retrySubject)
			return
		}
		s.fail(a, w)
		return
	}
	identity, err := verifyIdentity(a.ctx, s.client, tokens.IDToken, clientID, a.nonce)
	if err != nil {
		if errors.Is(err, errIdentityUnavailable) {
			s.failRetry(a, w, clientID, a.retrySubject)
			return
		}
		s.fail(a, w)
		return
	}
	if a.retrySubject != "" && identity.Subject != a.retrySubject {
		s.fail(a, w)
		return
	}
	s.commit(a, w, identity, tokens)
}

func (s *Service) fail(a *attempt, w http.ResponseWriter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == a {
		s.finishLocked(a, Failed, nil)
	}
	callbackReply(w, http.StatusBadRequest, "Authorization could not be completed. Return to the app.")
}

// Keep the issued client only for a recoverable failure, and only for
// a bounded subsequent retry of this provider name.
func (s *Service) failRetry(a *attempt, w http.ResponseWriter, clientID, subject string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == a {
		s.rememberRetry(a, clientID, subject)
		s.finishLocked(a, Failed, nil)
	}
	callbackReply(w, http.StatusBadRequest, "Authorization could not be completed. Return to the app and retry.")
}

func (s *Service) rememberRetry(a *attempt, clientID, subject string) {
	if a.request.Mode == Register && a.ctx.Err() == nil {
		s.retry = &pendingRegistration{provider: a.request.Provider, clientID: clientID, subject: subject, expiresAt: a.status.ExpiresAt}
	}
}

func (s *Service) commit(a *attempt, w http.ResponseWriter, identity modelaccounts.VerifiedIdentity, tokens modelaccounts.Credentials) {
	s.mu.Lock()
	if s.current != a || a.ctx.Err() != nil || s.closed {
		s.mu.Unlock()
		callbackReply(w, http.StatusGone, "This authorization attempt is no longer active.")
		return
	}
	a.staging = true
	s.staging = true
	s.work.Add(1)
	s.mu.Unlock()
	defer s.work.Done()
	// The store stages keyring chunks outside the attempt mutex. Cancellation
	// can interrupt staging, and publication admits only the current attempt.
	gate := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.current != a || a.ctx.Err() != nil || s.closed {
			return ErrUnavailable
		}
		a.publishing = true
		return nil
	}
	var account modelaccounts.Registration
	var err error
	if a.request.Mode == Register {
		account, err = s.store.RegisterReserved(a.ctx, a.reservation, a.request.Provider, identity, tokens, gate)
	} else {
		var release func(bool)
		if s.beforeReplace != nil {
			release, err = s.beforeReplace(a.ctx, a.selected.ID, a.selected.Generation)
		}
		if err == nil {
			account, err = s.store.ReauthorizeCredentials(a.ctx, a.selected.ID, a.selected.Generation, identity, tokens, a.request.Mode == EnablePlan, gate)
		}
		if release != nil {
			release(err == nil)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.staging = false
	if s.current != a {
		callbackReply(w, http.StatusGone, "This authorization attempt is no longer active.")
		return
	}
	if err != nil {
		if errors.Is(err, modelaccounts.ErrCredentialsUnavailable) || errors.Is(err, modelaccounts.ErrManifestUnavailable) || errors.Is(err, modelaccounts.ErrRecoveryRequired) {
			s.rememberRetry(a, identity.ClientID, identity.Subject)
		}
		s.finishLocked(a, Failed, nil)
		callbackReply(w, http.StatusBadRequest, "Authorization could not be saved. Return to the app.")
		return
	}
	if a.request.Mode == Register {
		s.retry = nil
	}
	state := Connected
	if !account.PlanGranted {
		state = PlanDisabled
	}
	s.finishLocked(a, state, &Account{ID: account.ID, Provider: account.Provider, Label: account.Label, Generation: account.Generation, Enabled: account.Enabled, PlanGranted: account.PlanGranted})
	callbackReply(w, http.StatusOK, "Authorization completed. You can close this tab and return to the app.")
}
