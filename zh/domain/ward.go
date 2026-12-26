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

import (
	"context"
	"errors"
	"strings"
	"time"
)

// WardView is the engine's read of the active ward: the name (sticky-ward
// checks, the parallel scheduler's path prefix) and, since 34, the
// directory — for READING what the ward holds (its skills), never for
// writing. Everything else a product knows about its ward stays behind
// the host's methods (reviewer P2-9).
type WardView struct {
	Name string
	// Dir is the ward's directory — for reading what the ward holds (its
	// skills, 34); never for writing (the daemon writes a ward only through
	// the deletion coordinator).
	Dir string
}

// WardLocator is the optional seam a ward provider implements to name a
// ward's directory for READING what it holds (its skills, 34) — without
// entering it: no last_used stamp, no transition, no lint. The provider
// builds the path from its own root; nobody else does.
type WardLocator interface {
	WardDir(name string) (dir string, ok bool)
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

// WardVault is the product's policy and read surface. Management and runtime
// writes are exposed through separate optional interfaces.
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
	// (constitution rule 1) and
	// the roster's VaultRoot field. Nothing else may build a path from it.
	Root() string
}

// WardLifecycle is the optional user-confirmed workspace management surface.
type WardLifecycle interface {
	RegisterWard(ctx context.Context, name, path, mode string) (WardInfo, error)
	RelocateWard(ctx context.Context, name, path, mode string) (WardInfo, error)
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

// WardRuntimeFiles lets the product manage portable files without exposing its paths to the engine.
type WardRuntimeFiles interface {
	ReadAgentPrompt(ward, agent string) (string, error)
	ReadRunInstructions(ward, legacyAgent string) (wardRules, agentPrompt string, err error)
	SaveAgentPrompt(ward, agent, prompt string, create bool) (func() error, error)
	ReadWardMemory(ward string) (string, error)
	RecordWardCompletion(ward, sessionID, title, status string, completedAt time.Time) error
}

// WardPromptSource identifies a legacy prompt independently of its text.
type WardPromptSource struct {
	Kind, Text, Revision string
}

// ErrWardPromptRevision reports that the legacy ward-file edit target changed.
var ErrWardPromptRevision = errors.New("the ward prompt source changed; reopen it before saving")

// WardInstructionsPlaceholder is what a ward's SYSTEM_INSTRUCTIONS.md was
// seeded with at setup for an authored agent (its instructions live in the
// registry): a sentence that tells the model nothing. It is recognised as
// "the daemon's to write" and as "nothing to put in a prompt".
const WardInstructionsPlaceholder = "# Ward instructions\n\nUse the selected agent’s operating instructions for its work in this ward."

// compiledWardInstructionsPrefix opens every compiled SYSTEM_INSTRUCTIONS.md.
const compiledWardInstructionsPrefix = "> Compiled from the agent definition"

// CompiledWardInstructions is the ward's SYSTEM_INSTRUCTIONS.md as the daemon
// compiles it from the ward's agent definition (`prompt` is the agent's
// rendered persona and operating instructions). The first line says what the
// file is and how to make the ward's rules your own: an edited file is never
// overwritten.
func CompiledWardInstructions(agent, prompt string) string {
	return compiledWardInstructionsPrefix + " " + agent + " — edit the agent to change these instructions, " +
		"or replace this file to give the ward rules of your own (an edited file is never overwritten).\n\n" +
		prompt + "\n"
}

// IsCompiledWardInstructions reports a SYSTEM_INSTRUCTIONS.md the daemon compiled.
func IsCompiledWardInstructions(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), compiledWardInstructionsPrefix)
}

// WardInstructionsReplaceable reports whether the daemon may write a ward's
// SYSTEM_INSTRUCTIONS.md: when it is absent, still the setup placeholder, or a
// previous compile. An operator's own ward rules are never overwritten.
func WardInstructionsReplaceable(current string) bool {
	t := strings.TrimSpace(current)
	return t == "" || t == strings.TrimSpace(WardInstructionsPlaceholder) || IsCompiledWardInstructions(t)
}

// WardRulesForPrompt is what a SYSTEM_INSTRUCTIONS.md contributes to a run's
// prompt as ward rules: the operator's text — never the placeholder (nothing
// to follow) and never a compiled file (the agent's own block already carries
// everything in it).
func WardRulesForPrompt(text string) string {
	if WardInstructionsReplaceable(text) {
		return ""
	}
	return text
}

// WardPromptSources provides guarded access to legacy prompt files for the editor.
type WardPromptSources interface {
	ReadAgentPromptSource(ward, agent string) (WardPromptSource, error)
	SaveAgentPromptIfCurrent(ward, agent, prompt, revision string) (func() error, error)
}

// WardLinkPolicy checks the model policy of an existing folder before it is linked.
type WardLinkPolicy interface {
	LocalOnlyFolder(path string) (bool, error)
}

// WardSetupInspection describes the recovery choices for a prospective ward.
type WardSetupInspection struct {
	Path, RegisteredPath, Fingerprint, Message  string
	Actions                                     []string
	LocalOnly, LocalityUnknown, HasInstructions bool
}

// WardSetupRequest binds a confirmed setup to the inspected ward and destination.
type WardSetupRequest struct {
	Ward, Path, Fingerprint, Action, OperationID, Agent, Prompt, ManifestDigest string
	ConfirmReplace, AllowRemote                                                 bool
}

// WardAgentSetup is the optional product seam used by the New Agent wizard.
type WardAgentSetup interface {
	InspectWardSetup(ctx context.Context, name, path string) (WardSetupInspection, error)
	CompletedWardSetup(ctx context.Context, req WardSetupRequest) (bool, error)
	// ConfirmWardSetup confirms a durable operation even after subsequent agent edits.
	ConfirmWardSetup(ctx context.Context, req WardSetupRequest) (bool, error)
	PrepareWardSetup(ctx context.Context, req WardSetupRequest) (func(commit bool) error, error)
}

// WardResultWriter is the product's optional explicit user-save operation.
// It saves a stored result under a ward-relative name and refuses overwrites.
type WardResultWriter interface {
	SaveWardResult(ctx context.Context, ward, messageID string, data []byte) (string, error)
}
