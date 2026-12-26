// Piece lifecycle: the inertial state machine each mounted piece runs.
//
// States: Sleeping → Loading → Active → Unloading → Sleeping, plus Failed.
//
// Three properties make the machine safe, each mapping to code below:
//
//   - Inertia: a piece runs at most one transition at a time. A change
//     that arrives mid-transition is picked up when the transition lands
//     (it re-checks the target), never raced.
//   - Committed view: on activation a piece snapshots the values it
//     activated against and reads those for its whole life — its own
//     teardown included — even if a replacement lands mid-flight.
//   - Drain before withdraw: a piece stops counting as a provider the
//     moment it begins unloading (its bindings withdraw FIRST, so
//     dependents see the loss at once), and its remaining undos run only
//     after every dependent has finished unloading.
//
// Failure is sticky: a piece whose On errored reports Failed and is not
// retried until its target changes (a real change in the environment).

package compose

import (
	"context"
)

// Mount registers a piece on the plate. The piece begins Sleeping and
// activates reactively as its needs are provided. Mounting a name that
// is already mounted returns the existing state unchanged.
func (p *Plate) Mount(spec Piece) *PieceState {
	p.mu.Lock()
	if p.pieces == nil {
		p.pieces = map[string]*PieceState{}
	}
	if ps, ok := p.pieces[spec.Name()]; ok {
		p.mu.Unlock()
		return ps
	}
	ps := &PieceState{plate: p, spec: spec, settled: make(chan struct{})}
	p.pieces[spec.Name()] = ps
	p.mu.Unlock()
	ps.refresh()
	return ps
}

// Unmount removes a piece from the plate, unloading it first if active.
// Blocks until the piece has fully torn down — effects undone, ctx
// cancelled, own() run — not merely until no transition is in flight.
func (p *Plate) Unmount(ctx context.Context, name string) error {
	p.mu.Lock()
	ps, ok := p.pieces[name]
	if ok {
		delete(p.pieces, name)
		p.retiring = append(p.retiring, ps)
	}
	p.mu.Unlock()
	if !ok {
		return nil
	}
	ps.retire()
	err := ps.WaitTornDown(ctx)
	p.mu.Lock()
	for i, x := range p.retiring {
		if x == ps {
			p.retiring = append(p.retiring[:i], p.retiring[i+1:]...)
			break
		}
	}
	p.mu.Unlock()
	return err
}

// declares reports whether the piece waits on slot b.
func (ps *PieceState) declares(b Binding) bool {
	for _, n := range ps.spec.Needs() {
		if n == b {
			return true
		}
	}
	return false
}

// targetDigest is the ordered provider ids of a piece's needs. A changed
// provider — even with an equal value — changes the digest, because
// provider ids are never reused.
type targetDigest []ProviderID

func (t targetDigest) satisfied() bool {
	for _, u := range t {
		if u == 0 {
			return false
		}
	}
	return true
}

func (t targetDigest) equal(o targetDigest) bool {
	if len(t) != len(o) {
		return false
	}
	for i := range t {
		if t[i] != o[i] {
			return false
		}
	}
	return true
}

func (ps *PieceState) computeTarget() targetDigest {
	needs := ps.spec.Needs()
	t := make(targetDigest, len(needs))
	for i, b := range needs {
		t[i] = b.uidOf()
	}
	return t
}

// refresh re-evaluates the piece against the world and schedules the
// transition its state and target call for, unless one is already running
// (inertia: the running transition re-checks the target when it lands).
func (ps *PieceState) refresh() {
	ps.mu.Lock()
	t := ps.computeTarget()
	if ps.targetSet && t.equal(ps.target) {
		ps.mu.Unlock()
		return
	}
	ps.target, ps.targetSet = t, true
	ps.mu.Unlock()
	ps.schedule()
}

// schedule starts the transition the current state and target require.
// The caller must not hold ps.mu. A claimed transition records the target
// it was claimed FOR, so when it lands the plate compares against that —
// not against the previous landing.
func (ps *PieceState) schedule() {
	ps.mu.Lock()
	start := ps.startLocked()
	if start != nil {
		ps.startedAt = ps.target
	}
	if start != nil {
		ps.startedAt = ps.target
	}
	ps.mu.Unlock()
	if start != nil {
		go start()
	}
}

// startLocked is the dispatch: given the current state and target it
// selects and CLAIMS the next transition, setting state and inflight
// before returning the function to run. The caller holds ps.mu. Claiming
// under the lock is what makes inflight never falsely false between two
// chained transitions — a provider's drain could otherwise observe a
// consumer as idle in the gap between a load landing and its chained
// unload being scheduled. Returns nil when nothing runs.
//
// A retired (unmounted) piece may only ever unload.
func (ps *PieceState) startLocked() func() {
	if ps.inflight {
		return nil
	}
	if ps.retired {
		if ps.state == Active {
			ps.state, ps.inflight = Unloading, true
			return ps.unload
		}
		return nil
	}
	want := ps.target.satisfied()
	switch ps.state {
	case Sleeping:
		if want {
			ps.state, ps.inflight = Loading, true
			return ps.load
		}
	case Failed:
		// Sticky: only a target that differs from the one we failed at
		// retries — a real change in the environment, not a timer. A
		// target that became unsatisfied clears the failure: the piece is
		// simply dormant again and will load when its needs return.
		if !want {
			if !ps.target.equal(ps.failedAt) {
				ps.err = nil
				ps.state = Sleeping
			}
		} else if !ps.target.equal(ps.failedAt) {
			ps.state, ps.inflight = Loading, true
			return ps.load
		}
	case Active:
		if !want || !ps.committedMatches(ps.target) {
			ps.state, ps.inflight = Unloading, true
			return ps.unload
		}
	case Unloading, Loading:
		// in flight; it re-checks the target on landing
	}
	return nil
}

// committedMatches reports whether the committed view still equals t.
func (ps *PieceState) committedMatches(t targetDigest) bool {
	needs := ps.spec.Needs()
	if len(ps.committed) != len(needs) || len(t) != len(needs) {
		return false
	}
	for i, b := range needs {
		if ps.committed[b].uid != t[i] {
			return false
		}
	}
	return true
}

// landed marks the transition finished, wakes waiters, and — under the
// same lock hold — claims the next transition if the target moved while
// THIS transition ran (inertia's chaining). The comparison is against
// startedAt — the target this transition was claimed for — never against
// the previous landing: a load claimed for [A2] that lands after A2 was
// withdrawn must chain an unload even if an earlier unload had landed on
// the same (now withdrawn) target. Comparing to the last landing hid
// exactly that case (reviewer P0). Claiming under the hold means inflight
// is never false between chained transitions.
//
// A retired piece always re-enters dispatch: if its load landed Active,
// startLocked runs the real unload (so its effects are undone, its ctx
// cancelled and its own() called). Parking it as Sleeping here leaked
// exactly those.
func (ps *PieceState) landed() {
	ps.mu.Lock()
	ps.inflight = false
	close(ps.settled)
	ps.settled = make(chan struct{})
	moved := ps.retired || !ps.target.equal(ps.startedAt)
	var start func()
	if moved {
		start = ps.startLocked()
		if start != nil {
			ps.startedAt = ps.target
		}
	}
	ps.mu.Unlock()
	if start != nil {
		go start()
	}
}

// load runs On under a fresh scope, commits the view on success, fails
// cleanly on error.
func (ps *PieceState) load() {
	ps.mu.Lock()
	t0 := ps.target
	scope := ps.plate.Scope()
	committed := make(map[Binding]committedBinding, len(t0))
	for i, b := range ps.spec.Needs() {
		var frozen any
		if sn, ok := b.(snapshottable); ok {
			frozen = sn.snapshot()
		}
		committed[b] = committedBinding{uid: t0[i], value: frozen}
	}
	ps.scope = scope
	view := &pieceView{committed: committed}
	ps.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background()) // ctx-ok: this ctx IS the piece's lifetime; cancelled at unload
	own, err := ps.spec.On(ctx, view, scope)

	ps.mu.Lock()
	if err != nil {
		ps.err = err
		ps.failedAt = t0
		ps.state = Failed
		ps.scope = nil
		cancel()
		ps.mu.Unlock()
		scope.close() // undoes whatever On registered before failing
		ps.landed()
		return
	}
	ps.err = nil
	ps.own = own
	ps.cancel = cancel
	ps.committed = committed
	ps.state = Active
	ps.mu.Unlock()
	ps.landed()
}

// unload is the one teardown path. Order matters and is the drain rule:
//  1. withdraw this piece's slot bindings first (dependents now see the
//     loss and begin their own teardown while we wait);
//  2. wait until every dependent has finished unloading;
//  3. run the scope's remaining undos newest-first, then the piece's own.
func (ps *PieceState) unload() {
	ps.mu.Lock()
	scope, own, cancel := ps.scope, ps.own, ps.cancel
	ps.scope, ps.own, ps.cancel = nil, nil, nil
	ps.mu.Unlock()

	// What this piece provides, read before its bindings are withdrawn:
	// the slots whose consumers must drain before we undo more.
	var provided []Binding
	if scope != nil {
		provided = scope.provides()
	}
	if cancel != nil {
		cancel() // the piece's ctx ends before its undos run
	}
	if scope != nil {
		scope.withdraw() // bindings go first; dependents see the loss
	}
	ps.plate.drain(ps, provided) // ctx-ok: a teardown barrier; a request ctx here could let a provider tear down under a live consumer
	if scope != nil {
		scope.close() // the remaining undos, newest first
	}
	if own != nil {
		own()
	}

	ps.mu.Lock()
	ps.committed = nil
	ps.state = Sleeping // if needs came back meanwhile, landed() chains a load
	ps.mu.Unlock()
	ps.landed()
}

// retire marks the piece removed from the plate so no new transition
// starts; a current one lands into a real unload.
func (ps *PieceState) retire() {
	ps.mu.Lock()
	ps.retired = true
	ps.mu.Unlock()
	ps.schedule()
}

// drain waits until every piece that declares a slot this piece provides
// is no longer in a transition — the "provider outlives consumer" rule
// made into a barrier. The caller has already withdrawn the bindings
// (that is what made dependents start unloading).
func (p *Plate) drain(provider *PieceState, provided []Binding) {
	if len(provided) == 0 {
		return
	}
	for _, ps := range p.drainablePieces() {
		if ps != provider && ps.declaresAny(provided) {
			// ctx-ok: goroutine-worker top (unload); never a request ctx.
			// WaitIdle on a Background ctx cannot fail; the discard is
			// deliberate and the reason is here, not in a lint exclusion.
			_ = ps.WaitIdle(context.Background())
		}
	}
}

// declaresAny reports whether the piece declares any of slots.
func (ps *PieceState) declaresAny(slots []Binding) bool {
	for _, n := range ps.spec.Needs() {
		for _, s := range slots {
			if n == s {
				return true
			}
		}
	}
	return false
}

// livePieces returns the mounted pieces (not the retiring ones): what
// notifySlot and the public readers see.
func (p *Plate) livePieces() []*PieceState {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*PieceState, 0, len(p.pieces))
	for _, ps := range p.pieces {
		out = append(out, ps)
	}
	return out
}

// drainablePieces returns mounted AND retiring pieces: the set a drain
// must wait on, since a retiring dependent is still tearing down.
func (p *Plate) drainablePieces() []*PieceState {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*PieceState, 0, len(p.pieces)+len(p.retiring))
	for _, ps := range p.pieces {
		out = append(out, ps)
	}
	out = append(out, p.retiring...)
	return out
}

// notifySlot re-evaluates every piece that declares s. Runs outside p.mu.
func (p *Plate) notifySlot(s Binding) {
	for _, ps := range p.livePieces() {
		if ps.declares(s) {
			ps.refresh()
		}
	}
}

// State returns the piece's current lifecycle state.
func (ps *PieceState) State() State {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.state
}

// Err returns the load error when State is Failed.
func (ps *PieceState) Err() error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.err
}

// Wait blocks until the piece is Active or Failed, or ctx ends. A piece
// that is Sleeping returns ErrNotSatisfied immediately: nothing is in
// flight to wait for.
func (ps *PieceState) Wait(ctx context.Context) error {
	for {
		ps.mu.Lock()
		st, err, ch := ps.state, ps.err, ps.settled
		ps.mu.Unlock()
		switch st {
		case Active:
			return nil
		case Failed:
			return err
		case Sleeping:
			return ErrNotSatisfied
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

// WaitIdle blocks until no transition is in flight, or ctx ends.
func (ps *PieceState) WaitIdle(ctx context.Context) error {
	for {
		ps.mu.Lock()
		inflight, ch := ps.inflight, ps.settled
		ps.mu.Unlock()
		if !inflight {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

// WaitTornDown blocks until the piece is retired and no longer Active,
// Loading or Unloading — nothing of it is left live — or ctx ends. For a
// piece that was never retired it degenerates to WaitIdle (the piece may
// legitimately be Active); Unmount is the only caller that retires.
func (ps *PieceState) WaitTornDown(ctx context.Context) error {
	for {
		ps.mu.Lock()
		retired, st, ch := ps.retired, ps.state, ps.settled
		ps.mu.Unlock()
		if retired && st != Active && st != Loading && st != Unloading {
			return nil
		}
		if !retired {
			return ps.WaitIdle(ctx)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}
