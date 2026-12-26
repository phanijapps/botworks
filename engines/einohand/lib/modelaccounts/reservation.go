package modelaccounts

import (
	"sync"

	"zbot/engine/einohand/lib/providers"
)

// Reservation holds one provider name from the start of an authorization
// until publication or cancellation. It cannot release a committed name.
type Reservation struct {
	mu        sync.Mutex
	namespace Namespace
	provider  string
	held      bool
}

// ReserveName reserves a provider identity before initiating remote enrollment.
func ReserveName(ns Namespace, provider string) (*Reservation, error) {
	if ns == nil || !providers.ValidManagedName(provider) {
		return nil, ErrInvalidRegistration
	}
	if err := ns.ReserveAccountName(provider); err != nil {
		return nil, err
	}
	return &Reservation{namespace: ns, provider: provider, held: true}, nil
}

// Release abandons an unpublished reservation. It is safe to call repeatedly.
func (r *Reservation) Release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releaseLocked(false)
}

func (r *Reservation) releaseLocked(committed bool) {
	if !r.held {
		return
	}
	if committed {
		r.namespace.CommitAccountName(r.provider)
	} else {
		r.namespace.ReleaseAccountName(r.provider)
	}
	r.held = false
}

// PublicationGate is called immediately before a durable authorization commit.
// The attempt owner uses it to linearize publication against cancellation.
type PublicationGate func() error
