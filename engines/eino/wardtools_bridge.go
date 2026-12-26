package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// wardToolSet builds this run's ward tool plane over the sticky host:
//
//   - ROOT runs (no agent, or the root default wiring) get the
//     STRUCTURAL tools (ward_use/ward_create — entering, switching, and
//     creating wards are root-only structural actions; the delegation
//     guard) plus the file tools.
//   - CHILD runs (delegated agents) get the FILE tools only: they act
//     inside the active ward through the bounded plane and read its
//     layout; structural ward mutations belong to the root.
//
// Runs without a host (wards unwired) get nothing.
func wardToolSet(in runInput) []domain.Tool {
	if in.wardHost == nil {
		return nil
	}
	// The product's host builds its own tool plane (domain.WardTools).
	// An inventory build captures it once on its own copy of in (so the
	// set offered and the set execOffered checks are the same values);
	// a direct caller that never went through inventory captures here.
	if !in.wardToolsCaptured {
		in.wardTools = wardPlane(in.wardHost)
	}
	wt := in.wardTools
	var set []domain.Tool
	for _, t := range wt.Read {
		if t != nil {
			set = append(set, t)
		}
	}
	for _, t := range []domain.Tool{wt.Write, wt.List, wt.Shell} {
		if t != nil {
			set = append(set, t)
		}
	}
	if !in.isChild {
		// ward_use / ward_create: root runs only, under the local-only policy.
		if wt.Use != nil {
			set = append(set, guardWardPolicy{inner: wt.Use, in: in})
		}
		if wt.Create != nil {
			set = append(set, guardWardPolicy{inner: wt.Create, in: in, create: true})
		}
	}
	return set
}

// SetWardProvider wires the ward tool plane: when a product bound the
// "wards" slot, root goal runs gain ward_use/ward_create + the ward file
// tools, and the session's active ward is STICKY across runs. Nil
// disables — the run proceeds with no ward tools (any combination).
func (a *Adapter) SetWardProvider(wp domain.WardProvider) {
	a.wards = wp
}

// ActiveWardName reads the actual hosted ward without creating a host.
func (a *Adapter) ActiveWardName(sessionID string) string {
	a.mu.Lock()
	host := a.wardHosts[sessionID]
	a.mu.Unlock()
	if host == nil {
		return ""
	}
	if view := host.Active(); view != nil {
		return view.Name
	}
	return ""
}

// wardHost returns the session's sticky ward host, creating it on
// first use (thread-safe; the host itself is mutexed).
func (a *Adapter) wardHost(sessionID string) domain.WardHost {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.wards == nil {
		return nil // no product bound the "wards" slot: no ward plane
	}
	if a.wardHosts == nil {
		a.wardHosts = map[string]domain.WardHost{}
	}
	h, ok := a.wardHosts[sessionID]
	if !ok {
		h = a.wards.NewHost()
		// Hosting transitions are observable (constitution rule 4): the
		// session's Timeline carries ward_entered / ward_created with the
		// typed payload — persisted durable-first, then published. The
		// binder records the session's ward binding on enter.
		binder := a.wardBinder
		h.SetOnTransition(func(tr domain.WardTransition) {
			if binder != nil {
				binder(sessionID, tr.Ward)
			}
			a.emitWardEvent(sessionID, tr)
		})
		a.wardHosts[sessionID] = h
	}
	return h
}

// emitWardEvent persists + publishes a ward_entered / ward_created
// Timeline event for the session (attempted-durable-first, the
// adapter's emit posture).
func (a *Adapter) emitWardEvent(sessionID string, tr domain.WardTransition) {
	kind := domain.EventWardEntered
	text := "entered ward " + tr.Ward
	if tr.Previous != "" {
		text = "switched ward " + tr.Previous + " → " + tr.Ward
	}
	if tr.Created {
		kind, text = domain.EventWardCreated, "created ward "+tr.Ward
	}
	payload := &domain.WardEventPayload{Ward: tr.Ward, Archetype: tr.Archetype, Previous: tr.Previous, Digest: tr.Digest}
	// Attributed to the run that triggered the transition (set at every
	// run's start; a session has one live run at a time).
	agent, execID := a.runAttribution(sessionID)
	evt := domain.TimelineEvent{
		ID: a.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: kind, Agent: agent, Text: text, Ward: payload,
		Timestamp: time.Now().UTC(),
	}
	raw, _ := json.Marshal(map[string]any{"text": text, "agent": agent, "ward": payload})
	_ = a.st.AppendEvent(store.Event{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Kind: string(kind), Payload: string(raw)}) //nolint:errcheck // attempted-durable-first (F-15 posture)
	if a.bus != nil {
		_ = a.bus.Publish(context.Background(), evt) //nolint:errcheck // fire-and-forget emit (F-15) // ctx-ok: F-15
	}
}

// runAttribution remembers the run currently executing in a session
// (agent + execution) so host-level events raised without a runInput —
// ward transitions — still carry attribution (run-legibility).
type runAttribution struct{ agent, execID string }

// setRunAttribution is called at every run's start (root or child).
func (a *Adapter) setRunAttribution(sessionID string, in runInput) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runAttr == nil {
		a.runAttr = map[string]runAttribution{}
	}
	a.runAttr[sessionID] = runAttribution{agent: in.agent(), execID: in.execID}
}

func (a *Adapter) runAttribution(sessionID string) (agent, execID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r, ok := a.runAttr[sessionID]; ok {
		return r.agent, r.execID
	}
	return domain.AgentRoot, ""
}

// filterWardTools applies an agent's tool allowlist to a mounted
// plane (ward tools incl. shell, MCP tools); nil allow = all.
func filterWardTools(set []domain.Tool, allow []string) []domain.Tool {
	if allow == nil {
		return set
	}
	keep := make(map[string]bool, len(allow))
	for _, n := range allow {
		keep[n] = true
	}
	out := set[:0:0]
	for _, t := range set {
		if keep[t.Def().Name] {
			out = append(out, t)
		}
	}
	return out
}

// SetMCPTools wires the retrieval plane: fn returns the live MCP tools,
// mounted on every engine run — root and delegated children alike.
func (a *Adapter) SetMCPTools(fn func() []domain.Tool) { a.mcpTools = fn }

// SetCapabilities wires the capability registry (15): with it, the
// research roster is the registry's research plane — the MCP capability
// arrives through it (live), so the separate MCP seam is not consulted —
// and every run's prompt gets the roster it actually offers.
func (a *Adapter) SetCapabilities(r *domain.CapabilityRegistry) { a.caps = r }

// SetDepthCap applies the configured delegation depth cap
// (`delegation.max_depth`; values below 1 are ignored). The root's grant
// is the cap itself, so 1 means the root may delegate and children never.
func (a *Adapter) SetDepthCap(n int) {
	if n >= 1 {
		a.depthCap = n
	}
}

// SetWardBinder wires the session-row ward binding: every ward enter
// (ward_use/ward_create, or EnsureWard) in a session fires fn with the
// session id and ward name (add-chat-modes — the sidebar re-groups and
// the next run pre-loads from the binding). Best-effort by contract.
func (a *Adapter) SetWardBinder(fn func(sessionID, ward string)) { a.wardBinder = fn }

// DropWard clears the session's in-memory ward (Leave): the next run
// starts unhosted instead of pre-loading the ward the user left.
func (a *Adapter) DropWard(sessionID string) {
	if a.wards == nil {
		return
	}
	a.wardHost(sessionID).Leave()
}

// EvictWard clears every cached host that currently holds the named ward.
// The caller excludes concurrent runs before invoking it.
func (a *Adapter) EvictWard(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, host := range a.wardHosts {
		if active := host.Active(); active != nil && active.Name == name {
			host.Leave()
		}
	}
}

// EnsureWard re-enters a session's bound ward on a fresh host (daemon
// restart recovery: the binding survives in the session row, the host
// does not). A host that already carries a ward keeps it — its state
// is newer than the row.
func (a *Adapter) EnsureWard(ctx context.Context, sessionID, ward string) error {
	if a.wards == nil {
		return fmt.Errorf("engine: wards not wired")
	}
	h := a.wardHost(sessionID)
	if h.Active() != nil {
		return nil
	}
	_, err := h.Reenter(ctx, ward)
	return err
}

// activeWardSection renders the ## Active Ward prompt section for a
// hosted run (the ward's own constitution + layout packet — the
// mini-bot model: a hosted run executes as the ward's agent). Empty
// when the run carries no ward.
func activeWardSection(in runInput) string {
	if in.wardHost == nil {
		return ""
	}
	view := in.wardHost.Active()
	if view == nil {
		return ""
	}
	return strings.Replace(in.wardHost.ActiveSection(), "ACTIVE WARD:", "## Active Ward\n", 1)
}

// SetMCPAdmission binds model requests to the live source capabilities.
func (a *Adapter) SetMCPAdmission(fn func(registry.Snapshot, []domain.MCPOrigin, func() error) error) {
	a.mcpAdmission = fn
}

// WithWardSourceIdentity binds a saved source to the current session ward for
// a short admission or commit. With no host for the session (no product
// bound the "wards" slot, or the session never hosted one) only UNHOSTED
// data can be authorized — the product host's own nil branch, reproduced
// here because under the seam the host is an interface that is genuinely
// nil, not a typed nil with nil-safe methods (reviewer P1-1).
func (a *Adapter) WithWardSourceIdentity(sessionID string, expected domain.WardSourceIdentity, bind func() error) error {
	a.mu.Lock()
	host := a.wardHosts[sessionID]
	a.mu.Unlock()
	if host == nil {
		if !expected.IsUnhosted() {
			return fmt.Errorf("ward source identity changed")
		}
		return bind()
	}
	return host.WithSourceIdentity(expected, false, bind)
}

// WithWardSourceCommit stages and commits while the current ward is pinned;
// with no host, only unhosted data commits (see WithWardSourceIdentity).
func (a *Adapter) WithWardSourceCommit(sessionID string, expected domain.WardSourceIdentity, prepare, commit func() error) error {
	a.mu.Lock()
	host := a.wardHosts[sessionID]
	a.mu.Unlock()
	if host == nil {
		if !expected.IsUnhosted() {
			return fmt.Errorf("ward source identity changed")
		}
		if err := prepare(); err != nil {
			return err
		}
		return commit()
	}
	return host.WithSourceCommit(expected, prepare, commit)
}

// canonicalWardPath normalizes the lexical spelling shared by handoff
// resolution and receipts: pure path math with no host state, so the
// engine owns it. It does not validate containment or touch the disk.
func canonicalWardPath(path string) string {
	return filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
}

// MCPToolNames is the live MCP tool roster as the engine offers it — the
// names SetMCPTools yields right now. Read-only, for composers and their
// tests to prove the MCP plane is wired (07: the root dropped the setter
// once and goal runs silently offered no MCP tools; the conformance
// manifest has no MCP scenario to catch it).
func (a *Adapter) MCPToolNames() []string {
	if a.mcpTools == nil {
		return nil
	}
	var out []string
	for _, t := range a.mcpTools() {
		if t != nil {
			out = append(out, t.Def().Name)
		}
	}
	return out
}
