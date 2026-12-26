package runtime

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/providers"
)

// Broker resolves credentials for one outbound request and cancels all
// admitted requests when an account lifecycle transition fences that session.
type Broker struct {
	store   *modelaccounts.Store
	catalog *providers.Catalog
	http    *http.Client
	mu      sync.Mutex
	gates   map[string]*accountGate
}
type accountGate struct {
	serial  sync.Mutex
	mu      sync.Mutex
	blocked bool
	next    uint64
	active  map[uint64]context.CancelFunc
}

var (
	// ErrUnavailable indicates a disabled, expired or changed account binding.
	ErrUnavailable = errors.New("ChatGPT account unavailable; check account settings")
)

// New initializes the passive account runtime; no network or keyring calls.
func New(store *modelaccounts.Store) *Broker {
	return &Broker{store: store, http: authClient(), gates: map[string]*accountGate{}}
}

// Accounts returns passive local registration metadata.
func (b *Broker) Accounts() []modelaccounts.Registration { return b.store.List() }

func (b *Broker) find(id string) (modelaccounts.Registration, bool) {
	for _, r := range b.store.List() {
		if r.ID == id {
			return r, true
		}
	}
	return modelaccounts.Registration{}, false
}
func (b *Broker) gate(id string) *accountGate {
	b.mu.Lock()
	defer b.mu.Unlock()
	g := b.gates[id]
	if g == nil {
		g = &accountGate{active: map[uint64]context.CancelFunc{}}
		b.gates[id] = g
	}
	return g
}
func (g *accountGate) fence() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.blocked = true
	for _, cancel := range g.active {
		cancel()
	}
}
func (g *accountGate) unblock() { g.mu.Lock(); defer g.mu.Unlock(); g.blocked = false }
func (g *accountGate) admit(ctx context.Context) (context.Context, func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.blocked {
		return nil, nil, ErrUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	g.next++
	id := g.next
	g.active[id] = cancel
	return ctx, func() { cancel(); g.mu.Lock(); delete(g.active, id); g.mu.Unlock() }, nil
}

// Available is a passive check against the original binding epoch.
func (b *Broker) Available(id string, epoch int64) bool {
	if !b.store.Ready() {
		return false
	}
	r, ok := b.find(id)
	if !ok || epoch != r.AdmissionEpoch || !r.Enabled || !r.PlanGranted || !r.HasCredentials {
		return false
	}
	g := b.gate(id)
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.blocked
}

// Acquire serializes renewal per registration and returns a cancelable lease.
// The caller must release it after consuming or closing the HTTP response.
func (b *Broker) Acquire(ctx context.Context, id string, epoch int64, model string) (context.Context, string, func(), error) {
	g := b.gate(id)
	g.serial.Lock()
	defer g.serial.Unlock()
	ctx, release, err := g.admit(ctx)
	if err != nil {
		return nil, "", nil, err
	}
	success := false
	defer func() {
		if !success {
			release()
		}
	}()
	r, ok := b.find(id)
	if !ok || r.AdmissionEpoch != epoch || !r.Enabled || !r.PlanGranted || !r.HasCredentials || (model != "" && !b.ModelAllowed(id, epoch, model)) {
		return nil, "", nil, ErrUnavailable
	}
	c, err := b.store.ReadCredentials(ctx, id, r.Generation)
	if err != nil {
		return nil, "", nil, ErrUnavailable
	}
	if time.Until(c.ExpiresAt) < 30*time.Second {
		next, err := b.refresh(ctx, r, c)
		if errors.Is(err, errTerminal) {
			g.fence()
			if _, clearErr := b.store.ExpireCredentials(context.WithoutCancel(ctx), id, r.Generation); clearErr != nil {
				return nil, "", nil, ErrUnavailable
			}
			return nil, "", nil, ErrUnavailable
		}
		if err != nil {
			return nil, "", nil, err
		}
		commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		updated, err := b.store.ReplaceCredentials(commitCtx, id, r.Generation, r.Identity, next)
		cancel()
		if err != nil {
			g.fence()
			return nil, "", nil, ErrUnavailable
		}
		if !updated.Enabled || !updated.PlanGranted {
			g.fence()
			return nil, "", nil, ErrUnavailable
		}
		c = next
	}
	if ctx.Err() != nil || !b.Available(id, epoch) {
		return nil, "", nil, ErrUnavailable
	}
	success = true
	return ctx, c.AccessToken, release, nil
}

// SetEnabled changes durable admission and cancels the prior generation.
func (b *Broker) SetEnabled(id string, generation int64, enabled bool) (modelaccounts.Registration, error) {
	g := b.gate(id)
	g.serial.Lock()
	defer g.serial.Unlock()
	r, ok := b.find(id)
	if !ok || r.Generation != generation {
		return modelaccounts.Registration{}, modelaccounts.ErrGenerationChanged
	}
	g.fence()
	updated, err := b.store.SetEnabled(id, generation, enabled)
	if err == nil {
		g.unblock()
	}
	return updated, err
}

// Disconnect stops admissions, tries remote revocation and clears credentials.
// The persisted state records whether remote revocation could be confirmed.
func (b *Broker) Disconnect(ctx context.Context, id string, generation int64) (modelaccounts.Registration, error) {
	g := b.gate(id)
	g.serial.Lock()
	defer g.serial.Unlock()
	r, ok := b.find(id)
	if !ok || r.Generation != generation {
		return modelaccounts.Registration{}, modelaccounts.ErrGenerationChanged
	}
	if !r.HasCredentials {
		return r, nil
	}
	g.fence()
	r, err := b.store.BeginDisconnect(id, generation)
	if err != nil {
		return modelaccounts.Registration{}, err
	}
	c, err := b.store.ReadCredentials(ctx, id, r.Generation)
	confirmed := errors.Is(err, modelaccounts.ErrNoCredentials)
	if err == nil {
		confirmed = b.revoke(ctx, r, c)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	updated, err := b.store.ClearSession(cleanup, id, r.Generation, !confirmed)
	if err == nil {
		g.unblock()
	}
	return updated, err
}

// PauseQuota fences all current leases and disables further admission.
func (b *Broker) PauseQuota(id string, epoch int64) {
	g := b.gate(id)
	g.serial.Lock()
	defer g.serial.Unlock()
	r, ok := b.find(id)
	if !ok || r.AdmissionEpoch != epoch {
		return
	}
	g.fence()
	if _, err := b.store.PauseQuota(id, r.Generation); err == nil {
		g.unblock()
	}
}

// Providers projects active registrations into the provider namespace.
func (b *Broker) Providers() []providers.Provider {
	out := []providers.Provider{}
	for _, r := range b.Accounts() {
		if r.Enabled && r.PlanGranted && r.HasCredentials {
			out = append(out, providers.NewAccountProvider(r.Provider, r.ID, r.AdmissionEpoch, b))
		}
	}
	return out
}

// SetCatalog binds the account-specific model admission snapshot before serving.
func (b *Broker) SetCatalog(c *providers.Catalog) { b.catalog = c }

// ModelAllowed requires the exact account catalog binding.
func (b *Broker) ModelAllowed(id string, epoch int64, model string) bool {
	if b.catalog == nil {
		return false
	}
	r, ok := b.find(id)
	if !ok || !b.Available(id, epoch) {
		return false
	}
	p := providers.NewAccountProvider(r.Provider, id, epoch, b)
	entry, ok := b.catalog.Lookup(r.Provider, model)
	return ok && entry.ProviderFingerprint == providers.Fingerprint(p)
}

// BeginReauthorization serializes verified credential replacement with every
// renewable lifecycle change. Its release is held until publication finishes.
func (b *Broker) BeginReauthorization(ctx context.Context, id string, generation int64) (func(bool), error) {
	g := b.gate(id)
	g.serial.Lock()
	r, ok := b.find(id)
	if !ok || r.Generation != generation || ctx.Err() != nil {
		g.serial.Unlock()
		return nil, modelaccounts.ErrGenerationChanged
	}
	g.mu.Lock()
	wasBlocked := g.blocked
	g.mu.Unlock()
	g.fence()
	return func(success bool) {
		if success || !wasBlocked {
			g.unblock()
		}
		g.serial.Unlock()
	}, nil
}

// PublishCatalog commits the discovered list only while its binding remains current.
func (b *Broker) PublishCatalog(id string, epoch int64, publish func()) error {
	g := b.gate(id)
	g.serial.Lock()
	defer g.serial.Unlock()
	if !b.Available(id, epoch) {
		return ErrUnavailable
	}
	publish()
	return nil
}
