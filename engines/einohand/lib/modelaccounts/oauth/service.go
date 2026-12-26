// Package oauth owns host-local ChatGPT authorization attempts.
package oauth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/providers"
)

// Mode identifies an explicit account authorization action.
type Mode string

// Supported authorization actions.
const (
	Register    Mode = "register"
	Reauthorize Mode = "reauthorize"
	EnablePlan  Mode = "enable_plan"
)

// State is a sanitized attempt outcome.
type State string

// Attempt states exposed to the local operator.
const (
	Waiting      State = "waiting_for_browser"
	Connected    State = "connected"
	PlanDisabled State = "plan_disabled"
	Denied       State = "denied"
	Expired      State = "expired"
	Canceled     State = "canceled"
	Failed       State = "failed"
)

// Request names either a new provider or an exact existing registration.
type Request struct {
	Mode       Mode
	Provider   string
	AccountID  string
	Generation int64
}

// Account is the safe subset of registration metadata for attempt status.
type Account struct {
	ID, Provider, Label  string
	Generation           int64
	Enabled, PlanGranted bool
}

// Status never contains OAuth credentials, client IDs, hints or callback URLs.
type Status struct {
	ID        string
	State     State
	ExpiresAt time.Time
	Account   *Account
}

var (
	// ErrBusy means an authorization attempt is already active.
	ErrBusy = errors.New("ChatGPT authorization already pending")
	// ErrRequest means the request does not identify an eligible registration.
	ErrRequest = errors.New("invalid ChatGPT authorization request")
	// ErrAttemptNotFound means the attempt is unknown or no longer retained.
	ErrAttemptNotFound = errors.New("ChatGPT authorization attempt not found")
	// ErrUnavailable means the host could not prepare authorization.
	ErrUnavailable = errors.New("ChatGPT authorization unavailable")
)

type attempt struct {
	request                          Request
	selected                         modelaccounts.Registration
	status                           Status
	state, nonce, verifier, redirect string
	host                             string
	hostID, clientID                 string
	retrySubject                     string
	retried                          bool
	ctx                              context.Context
	cancel                           context.CancelFunc
	server                           *http.Server
	claimed                          bool
	reservation                      *modelaccounts.Reservation
	staging, publishing              bool
}

type pendingRegistration struct {
	provider, clientID, subject string
	expiresAt                   time.Time
}

// Service owns at most one active authorization and the latest terminal status.
// The caller is responsible for host-operator authorization before calling Begin.
type Service struct {
	mu            sync.Mutex
	ctx           context.Context
	store         *modelaccounts.Store
	namespace     modelaccounts.Namespace
	appName       string
	client        *http.Client
	launch        func(string) error
	lifetime      time.Duration
	current       *attempt
	last          Status
	closed        bool
	work          sync.WaitGroup
	staging       bool
	retry         *pendingRegistration
	beforeReplace func(context.Context, string, int64) (func(bool), error)
}

// New creates a passive service. No listener, keyring lookup or network request
// happens until an explicitly authorized Begin call.
func New(ctx context.Context, store *modelaccounts.Store, namespace modelaccounts.Namespace, appName string) *Service {
	return &Service{ctx: ctx, store: store, namespace: namespace, appName: appName, client: newHTTPClient(nil), launch: openSystemBrowser, lifetime: 5 * time.Minute}
}

// Begin prepares a loopback listener and opens the system browser locally.
func (s *Service) Begin(request Request) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil || s.store == nil || s.namespace == nil || s.appName == "" {
		return Status{}, ErrUnavailable
	}
	if s.current != nil || s.staging {
		return Status{}, ErrBusy
	}
	selected, err := s.selectRegistration(request)
	if err != nil {
		return Status{}, err
	}
	var reservation *modelaccounts.Reservation
	if request.Mode == Register {
		reservation, err = modelaccounts.ReserveName(s.namespace, request.Provider)
		if err != nil {
			return Status{}, err
		}
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.lifetime)
	host, err := s.store.HostID()
	if err != nil {
		cancel()
		if reservation != nil {
			reservation.Release()
		}
		return Status{}, ErrUnavailable
	}
	deadline, _ := ctx.Deadline()
	clientID := initialClient
	if request.Mode != Register {
		clientID = selected.Identity.ClientID
	}
	var retrySubject string
	if s.retry != nil && time.Now().Before(s.retry.expiresAt) && request.Mode == Register && request.Provider == s.retry.provider {
		clientID = s.retry.clientID
		retrySubject = s.retry.subject
	}
	s.retry = nil
	a := &attempt{request: request, selected: selected, ctx: ctx, cancel: cancel, hostID: host, clientID: clientID, reservation: reservation, retrySubject: retrySubject, status: Status{ID: "auth-" + randomValue(), State: Waiting, ExpiresAt: deadline.UTC()}}
	status, err := s.startLocked(a)
	if err != nil && reservation != nil {
		reservation.Release()
	}
	return status, err
}

// startLocked prepares fresh proofs and the exact callback for each code grant.
func (s *Service) startLocked(a *attempt) (Status, error) {
	if a.ctx.Err() != nil {
		a.cancel()
		return Status{}, ErrUnavailable
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		a.cancel()
		return Status{}, ErrUnavailable
	}
	a.host = listener.Addr().String()
	a.state, a.nonce, a.verifier = randomValue(), randomValue(), randomValue()
	a.redirect = "http://" + a.host + callbackPath
	a.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.callback(a, w, r) }), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10}
	s.current = a
	go s.serve(a, listener)
	if err := s.launch(authorizationURL(a, a.hostID, s.appName)); err != nil {
		s.finishLocked(a, Failed, nil)
		return s.last, ErrUnavailable
	}
	return a.status, nil
}

// retryGrant discards an invalid code and starts one fresh grant using the
// already-issued client ID, within the original attempt's expiry.
func (s *Service) retryGrant(a *attempt, clientID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != a || a.retried || a.ctx.Err() != nil {
		return false
	}
	ctx, cancel := context.WithDeadline(s.ctx, a.status.ExpiresAt)
	next := &attempt{request: a.request, selected: a.selected, status: a.status, hostID: a.hostID, clientID: clientID, retried: true, ctx: ctx, cancel: cancel, reservation: a.reservation, retrySubject: a.retrySubject}
	defer a.cancel()
	if _, err := s.startLocked(next); err != nil {
		if s.current == a {
			s.finishLocked(a, Failed, nil)
		}
		return false
	}
	a.reservation = nil
	return true
}

func (s *Service) selectRegistration(request Request) (modelaccounts.Registration, error) {
	if request.Mode == Register {
		if !providers.ValidManagedName(request.Provider) || request.AccountID != "" || request.Generation != 0 {
			return modelaccounts.Registration{}, ErrRequest
		}
		for _, account := range s.store.List() {
			if account.Provider == request.Provider {
				return modelaccounts.Registration{}, ErrRequest
			}
		}
		return modelaccounts.Registration{}, nil
	}
	if (request.Mode != Reauthorize && request.Mode != EnablePlan) || request.Provider != "" || request.AccountID == "" || request.Generation < 1 {
		return modelaccounts.Registration{}, ErrRequest
	}
	for _, account := range s.store.List() {
		if account.ID == request.AccountID {
			if account.Generation != request.Generation {
				return modelaccounts.Registration{}, modelaccounts.ErrGenerationChanged
			}
			return account, nil
		}
	}
	return modelaccounts.Registration{}, ErrRequest
}

func (s *Service) serve(a *attempt, listener net.Listener) {
	go func() {
		<-a.ctx.Done()
		s.mu.Lock()
		if s.current == a && !a.publishing {
			state := Canceled
			if errors.Is(a.ctx.Err(), context.DeadlineExceeded) {
				state = Expired
			}
			s.finishLocked(a, state, nil)
		}
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 3*time.Second)
		defer cancel()
		if err := a.server.Shutdown(ctx); err != nil {
			if err := a.server.Close(); err != nil {
				return
			}
		}
	}()
	if err := a.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.current == a && !a.publishing {
			s.finishLocked(a, Failed, nil)
		}
	}
}

func (s *Service) finishLocked(a *attempt, state State, account *Account) {
	if a.reservation != nil && !a.staging {
		a.reservation.Release()
	}
	if state != Failed {
		s.retry = nil
	}
	a.status.State = state
	a.status.Account = account
	s.last = a.status
	s.current = nil
	a.cancel()
}

func copyStatus(status Status) Status {
	if status.Account != nil {
		account := *status.Account
		status.Account = &account
	}
	return status
}

// Poll reads the latest status without touching credentials or the network.
func (s *Service) Poll(id string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil && s.current.status.ID == id {
		return copyStatus(s.current.status), nil
	}
	if id != "" && s.last.ID == id {
		return copyStatus(s.last), nil
	}
	return Status{}, ErrAttemptNotFound
}

// Cancel terminates an attempt unless its commit has already completed.
func (s *Service) Cancel(id string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil && s.current.status.ID == id {
		if s.current.publishing {
			return Status{}, ErrBusy
		}
		s.finishLocked(s.current, Canceled, nil)
		return copyStatus(s.last), nil
	}
	if id != "" && s.last.ID == id {
		return copyStatus(s.last), nil
	}
	return Status{}, ErrAttemptNotFound
}

// Close cancels pending work at daemon shutdown.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.retry = nil
	if s.current != nil && !s.current.publishing {
		s.finishLocked(s.current, Canceled, nil)
	}
	s.mu.Unlock()
	s.work.Wait()
	s.client.CloseIdleConnections()
}

// SetPublicationHooks wires account admission fencing before serving.
func (s *Service) SetPublicationHooks(before func(context.Context, string, int64) (func(bool), error)) {
	s.beforeReplace = before
}
