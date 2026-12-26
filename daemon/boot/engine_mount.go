package boot

import (
	"context"
	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/surface"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"
	handskills "zbot/engine/einohand/skills"
	"zbot/shard/memory/alaya"
	toolspiece "zbot/shard/tools"
	"zbot/shard/tools/mcp"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// ONE ENGINE (30): einohand is the engine, mounted on the seam —
// `domain.AgentEngine` on the plate's engine slot — by engine_einohand.go.
// The shared recipe knows only the seam and the kit below.

// engineMountInputs is what the recipe hands the engine's wiring.
type engineMountInputs struct {
	artifacts        domain.ArtifactPublisher
	connectorAction  domain.ConnectorActionRunner
	connectorCatalog domain.ConnectorActionCatalog
	components       *surface.Catalog
	cfg              config.Config
	reg              *registry.Registry
	provStore        *providers.Store
	db               *store.Store
	bus              *eventbus.Bus
	alayaSys         *alaya.System
	caps             *domain.CapabilityRegistry
	wardProvider     domain.WardProvider // nil: no wards in this daemon
	renderKind       func(kind string, inputs sysprompt.Inputs, dynamicOnly bool) (string, error)
	pinKind          func(string) (sysprompt.RenderPinned, error)
	// skillRows is the session's skills (34): the engine's `karta skill list`.
	skillRows func(sessionID string) []registry.SkillEntry
	// contextPolicies is the context policy per model (37); nil = the
	// engine's standard policy, `compaction.One` (39).
	contextPolicies func(provider, modelID string) compaction.ContextPolicy
	// delegation is the operator's hold on the delegation tree (40): the
	// engine offers `karta delegate` to a root while max_depth is above 0.
	delegation config.DelegationConfig
	paths      config.Paths
}

// engineKit is what the engine's wiring hands back: the engine (already
// published on the slot) and what the shared recipe needs from it.
type engineKit struct {
	// catalog and budget: the model facts every consumer needs (chat, the
	// intent wrapper, the resource index).
	catalog *providers.Catalog
	budget  func(provider, model string) (int, error)

	// Session hosts (20): ensureWard re-enters the session's ward before a
	// run; activeWardName names a session's hosted ward (the hosts bind
	// the session on every enter themselves).
	ensureWard     func(ctx context.Context, sessionID, ward string) error
	activeWardName func(sessionID string) string
	activeWardView func(sessionID string) *domain.WardView // the session's hosted ward (34: its skills)

	// chatTools (24): the chat exchange's tools — the engine's one command
	// tool over the guarded set the chat plane computes.
	chatTools func(typed []domain.Tool, sessionID string, host domain.WardHost) []domain.Tool
	chatCard  func(host domain.WardHost, sessionID string) (domain.Tool, chat.ExchangeCard)
	// chatPick (S2a) admits a skill the person picked for a message — the
	// same rows, roots, rules and hooks as the verb — before anything is stored.
	chatPick func(ctx context.Context, sessionID, name, hash string) (*handskills.PreparedPick, error)

	// dropWard: the session's host forgets its ward on LeaveWard; evictWard:
	// every host in a ward leaves it on DeleteWard (30 — the session hosts
	// answer the two routes the eino engine's droppers used to).
	dropWard, evictWard   func(name string)
	clearAttachmentCopies func(sessionID string)

	// defaultSteps is the step budget a run gets (28): the engine's
	// default, told to the model.
	defaultSteps int

	// runDir is the run-directory policy per session (20): the chat plane's
	// sticky host gets it so a chat's shell works without a ward.
	runDir func(sessionID string) string
}

// restoreCatalog builds the model catalog from the store and the provider
// snapshot — the engine-free half of routing.
func restoreCatalog(db *store.Store, provStore *providers.Store) *providers.Catalog {
	catalog := modelrouting.RestoreCatalog(db)
	wireCatalogFacts(catalog, provStore)
	return catalog
}

// mountTools mounts the tool plane (builtins + the live MCP executor): the
// capability plane reads it per run.
func (m *mounts) mountTools(ctx context.Context, logf func(string, ...any)) *mcp.Executor {
	reg, _, _ := m.registry.Get() // live: mounted and waited in mountAll
	ps := m.plate.Mount(&toolspiece.Piece{
		Slot: m.tools, Registry: m.mcpSpecs, ExecutorSlot: m.mcp, Log: logf, Capabilities: m.caps,
		Specs: func() map[string]domain.MCPSpec { return reg.Snapshot().MCPs },
	})
	if err := m.wait(ctx, toolspiece.SlotName, ps); err != nil {
		panic(err) // mountAll-style: the daemon cannot serve a tool plane it could not evaluate
	}
	x, _, _ := m.mcp.Get()
	return x
}
