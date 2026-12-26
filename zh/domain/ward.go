// The ward seam: what the ENGINE calls on wards, and nothing more.
//
// Wards are a product concern — the vault, its layout, its linter, its
// UI belong to the product (agent-jk/wards). But the engine RUNS wards:
// it holds a sticky host per session, builds the ward tool plane from it,
// and reads local-only / orchestrator-model policy off the vault. This
// file is exactly that surface — every name here is one the engine
// calls — so a product without wards leaves the slot unbound and the
// engine's ward tool plane never mounts. That is the "any combination"
// guarantee made concrete.
//
// The product implements it; shards/engine/wardtest is the reference
// implementation the engine's tests run against. The engine never names
// the vault's type or layout: it asks by ward NAME, never by path.

package domain

import "context"

// WardView is the engine's read of the active ward. Deliberately one
// field: the engine only ever needs the name (sticky-ward checks, the
// parallel scheduler's path prefix). Everything else a product knows
// about its ward stays behind the host's methods (reviewer P2-9).
type WardView struct {
	Name string
}

// WardTransition is one ward enter/switch/create, for the timeline.
type WardTransition struct {
	Ward      string
	Previous  string
	Created   bool
	Archetype string
	Digest    string
}

// WardHost is the engine's per-session handle on wards: sticky, the
// active ward surviving across runs until Leave.
type WardHost interface {
	// Active returns the current ward view, or nil when none is hosted.
	Active() *WardView
	// Reenter makes name the active ward (entering or switching). The
	// product refuses an unknown name here; only ward_create may create.
	Reenter(ctx context.Context, name string) (*WardView, error)
	// Leave drops the active ward, if any.
	Leave()
	// SetOnTransition installs the hook the engine uses to emit the
	// ward_entered / ward_created timeline events.
	SetOnTransition(fn func(WardTransition))
	// Tools is the ward tool plane for this host, by kind. The engine
	// assembles exactly the set a run is allowed, and captures the plane
	// ONCE per inventory build: a ward read is recognised by identity
	// against that captured plane, so Tools() may build fresh values per
	// call. Two offered tools must never share a name (the inventory is
	// keyed by it).
	Tools() WardTools
	// ActiveSection renders the "## Active Ward" prompt section for the
	// hosted ward — the product's presentation of its own layout — or ""
	// when unhosted. The engine places it; the product writes it.
	ActiveSection() string
	// Exists reports whether a ward-relative path exists — the handoff
	// check that a declared deliverable is a real file.
	Exists(rel string) (bool, error)
	// LocalOnlyWard reports whether ENTERING the named ward would make
	// the session local-only — the policy read behind the engine's
	// "select a local-only ward before the run" rule, asked by name so
	// the engine never computes a vault path.
	LocalOnlyWard(name string) (bool, error)
	// LocalOnlyTemplate is LocalOnlyWard for a ward about to be CREATED
	// from the named archetype. An archetype the product does not know
	// returns ErrUnknownWardArchetype: the engine then lets the real
	// ward_create refuse it, instead of guessing.
	LocalOnlyTemplate(archetype string) (bool, error)
	// SourceIdentity captures the hosted ward's identity before a read is
	// dispatched, so the result can be re-authorized against the ward it
	// came from. Unhosted = the unhosted identity.
	SourceIdentity() (WardSourceIdentity, error)
	// WithSourceIdentity binds a read under an expected identity: it
	// holds the identity stable until bind returns (sameEpoch: the ward
	// must not have been re-entered in a new epoch).
	WithSourceIdentity(expected WardSourceIdentity, sameEpoch bool, bind func() error) error
	// WithWardIdentity binds under an expected identity without the
	// same-epoch requirement — the review path's guard.
	WithWardIdentity(expected WardSourceIdentity, bind func() error) error
	// WithSourceCommitSameEpoch is the commit form under the same-epoch
	// requirement.
	WithSourceCommitSameEpoch(expected WardSourceIdentity, prepare, commit func() error) error
	// WithSourceCommit is the atomic-result form: prepare runs under the
	// held identity, commit persists, both under the same guard.
	WithSourceCommit(expected WardSourceIdentity, prepare, commit func() error) error
}

// ErrUnknownWardArchetype reports an archetype the product has no template for.
var ErrUnknownWardArchetype = errStr("ward: unknown archetype")

// WardTools is the ward tool plane, by kind — each a Tool the model
// may be offered, built over the host. Constructors return nil when
// the product's ward model does not offer that kind.
type WardTools struct {
	Use    Tool
	Create Tool
	// Index is the read-only ward ROSTER tool the chat model uses to
	// decide use-existing vs create-new (08: the product's chat plane
	// named it; the goal-run plane does not offer it).
	Index Tool
	List  Tool
	Read  []Tool
	Write Tool
	Shell Tool
}

// WardVault is the product's surface over its vault — read-only except
// for the one write the constitution sanctions (ward deletion, rule 1).
// The engine's local-only / orchestrator-model rules ask it by ward name;
// the daemon's ward handlers read the roster, a ward's detail and lint
// findings through it (06), and its deletion coordinator is the ONLY
// caller permitted to use Root() for a write. The engine never computes
// a vault path.
type WardVault interface {
	// LocalOnlyWard reports whether the named ward is local-only.
	LocalOnlyWard(name string) (bool, error)
	// OrchestratorModel returns the named ward's pinned orchestrator
	// model ("" when the ward names none).
	OrchestratorModel(name string) string
	// Index is the roster of wards in the vault, for GET /api/wards.
	Index(ctx context.Context) ([]WardInfo, error)
	// Detail is one ward's info, lint findings and layout, for
	// GET /api/wards/{name}. An unknown name returns ErrUnknownWard.
	Detail(ctx context.Context, name string) (WardDetail, error)
	// Root is the vault root — for the daemon's ward-DELETION coordinator
	// (constitution rule 1: the one vault write the daemon performs) and
	// the roster's VaultRoot field. Nothing else may build a path from it.
	Root() string
}

// WardProvider is what the engine Needs on the "wards" slot: a factory
// for per-session hosts over the product's vault. Unbound = no wards.
type WardProvider interface {
	// Vault is the product's policy surface.
	Vault() WardVault
	// NewHost opens a per-session sticky host.
	NewHost() WardHost
}

// CapabilityPublisher is implemented by a WardProvider that publishes its
// tool capability itself (the product's host): the composition root
// relays what it returns into the registry — the account of the ward tools
// is written where the tools are, never in the root (15).
type CapabilityPublisher interface {
	WardProvider
	Capabilities() []Capability
}

// Provider is the ward plane's tools as one provider — index, use,
// create, list, write, shell, then the reads — the nil kinds skipped. For rosters and registries; a run's host still builds
// the set it offers through the engine's inventory.
func (w WardTools) Provider() Provider {
	return WardToolsProvider(w)
}

type wardToolsProvider struct{ w WardTools }

// WardToolsProvider adapts a WardTools value to domain.Provider.
func WardToolsProvider(w WardTools) Provider { return wardToolsProvider{w: w} }

func (p wardToolsProvider) Tools() []Tool {
	w := p.w
	var out []Tool
	for _, t := range []Tool{w.Index, w.Use, w.Create, w.List, w.Write, w.Shell} {
		if t != nil {
			out = append(out, t)
		}
	}
	out = append(out, w.Read...)
	return out
}
