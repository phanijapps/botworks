package boot

import (
	"context"

	"zbot/shard/engine/config"
	"zbot/shard/engine/modelrouting"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/recoverypiece"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/shard/engine/synthesis"
	toolspiece "zbot/shard/tools"
	"zbot/shard/tools/mcp"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// THE SWITCH (23): engines are chosen at build time. The shared recipe
// knows only the seam — `domain.AgentEngine` on the plate's engine slot —
// and the optional machinery an engine may hand back. Each engine's wiring
// lives in its own tagged file: engine_eino.go (//go:build !einohand, the
// default) and engine_einohand.go (//go:build einohand). Exactly one of
// them is compiled into a binary; the other's engine is not in it at all.

// engineMountInputs is what the recipe hands either engine's wiring.
type engineMountInputs struct {
	cfg          config.Config
	reg          *registry.Registry
	provStore    *providers.Store
	db           *store.Store
	bus          *eventbus.Bus
	caps         *domain.CapabilityRegistry
	wardProvider domain.WardProvider // nil: no wards in this daemon
	paths        config.Paths
}

// recoveryDeps is what the recovery piece's recipe needs that is not a
// piece (the engine's recovery-facing wiring is the kit's recovery func).
type recoveryDeps struct {
	db                *store.Store
	providerStore     *providers.Store
	catalog           *providers.Catalog
	vault             domain.WardVault // nil: no wards in this daemon
	bus               *eventbus.Bus
	budget            func(string, string) (int, error)
	slowObservationMS int
}

// engineKit is what a wiring hands back: the engine (already published on
// the slot) and the optional machinery the shared recipe calls only when
// non-nil. A nil member means "this engine has no such thing" — the recipe
// skips it, and a route that depends on it answers unavailable.
type engineKit struct {
	// catalog and budget: the model facts every build needs (chat, the
	// intent wrapper, the resource index) — built the same way by both.
	catalog *providers.Catalog
	budget  func(provider, model string) (int, error)

	// bindWards persists a session's ward binding when the engine enters
	// a ward (eino); ensureWard re-enters it before a run (eino);
	// activeWardName names a session's hosted ward (eino; einohand has no
	// ward hosting until change 20: bindWards and ensureWard nil, and a
	// stub that names no ward).
	bindWards      func(db *store.Store)
	ensureWard     func(ctx context.Context, sessionID, ward string) error
	activeWardName func(sessionID string) string

	// setModelValidator gives the engine the routing validator the intent
	// wrapper builds (eino). progressiveSkills: the eino skill tool.
	setModelValidator func(v func(context.Context, string, domain.IntentModelProposal) error)
	progressiveSkills bool

	// afterToolsMounted lets the engine adopt the live MCP executor
	// (eino's MCP tools and admission). einohand reads the capability
	// plane per run instead.
	afterToolsMounted func(x *mcp.Executor)

	// recovery is the recovery piece's Configure recipe (eino: the
	// synthesis service with its guards). nil: the piece is not mounted
	// and the synthesis routes answer unavailable.
	recovery func(live recoverypiece.Live, d recoveryDeps) (*synthesis.Service, error)

	// droppers clear engine-held state on Leave / eviction / clear.
	dropWard, evictWard, dropSourceIndex func(sessionID string)

	// rendersRoster: the engine replaces the persona's tool-roster marker
	// with its live inventory at model time (eino). An engine that does not
	// must not be sent the marker (zh/domain: "a composed prompt that still
	// carries the marker at model time is a bug") — the persona is composed
	// without it.
	rendersRoster bool
}

// restoreCatalog builds the model catalog from the store and the provider
// snapshot — the engine-free half of routing.
func restoreCatalog(db *store.Store, provStore *providers.Store) *providers.Catalog {
	catalog := modelrouting.RestoreCatalog(db)
	wireCatalogFacts(catalog, provStore)
	return catalog
}

// mountTools mounts the tool plane (builtins + the live MCP executor) and
// hands the executor to the engine when it has a use for it.
func (m *mounts) mountTools(ctx context.Context, kit *engineKit, logf func(string, ...any)) *mcp.Executor {
	reg, _, _ := m.registry.Get() // live: mounted and waited in mountAll
	ps := m.plate.Mount(&toolspiece.Piece{
		Slot: m.tools, Registry: m.mcpSpecs, ExecutorSlot: m.mcp, Log: logf, Capabilities: m.caps,
		Specs: func() map[string]domain.MCPSpec { return reg.Snapshot().MCPs },
	})
	if err := m.wait(ctx, toolspiece.SlotName, ps); err != nil {
		panic(err) // mountAll-style: the daemon cannot serve a tool plane it could not evaluate
	}
	x, _, _ := m.mcp.Get()
	if kit.afterToolsMounted != nil {
		kit.afterToolsMounted(x)
	}
	return x
}
