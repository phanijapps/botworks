//go:build !einohand

package boot

// The DEFAULT build's engine wiring (23): everything that names the eino
// engine lives here or in the files tagged with this one
// (session_state_wiring.go, session_eviction.go, evidence_review.go). The
// shared recipe (boot.go, mount.go, researchpath.go, intentwiring.go)
// speaks only the seam and the kit this file fills.

import (
	"context"
	"fmt"
	"log"

	einoengine "zbot/engine/eino"
	"zbot/engine/eino/piece"
	"zbot/shard/engine/config"
	"zbot/shard/engine/hooks"
	"zbot/shard/engine/modelrouting"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/shard/tools/mcp"
	"zbot/zh/domain"
)

// mountEngine mounts the eino engine through its piece, with today's
// Configure sequence whole, and fills the kit.
func (m *mounts) mountEngine(ctx context.Context, in engineMountInputs, kit *engineKit) error {
	ps := m.plate.Mount(&piece.Engine{
		Deps: piece.Deps{ProviderStore: in.provStore, Store: in.db, Bus: in.bus, Tools: in.caps.ProviderFor(domain.PlaneResearch), Snapshot: in.reg.Snapshot},
		Configure: func(eng *einoengine.Adapter) error {
			return configureEino(ctx, eng, in, kit)
		},
		Slot: m.engine,
	})
	switch err := ps.Wait(ctx); {
	case err == nil:
		if _, _, ok := m.engine.Get(); !ok {
			return fmt.Errorf("mount engine: the seam slot is unbound")
		}
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		return fmt.Errorf("mount engine: %w", err)
	}
}

// configureEino is the ordered, fallible prefix of the engine's
// configuration — the twenty-odd setters, the catalog and routing, the
// session-state and compactor wiring — exactly as boot.go ran it before 23.
func configureEino(ctx context.Context, eng *einoengine.Adapter, in engineMountInputs, kit *engineKit) error {
	cfg, reg, provStore, db := in.cfg, in.reg, in.provStore, in.db
	// The planes derive from the registry (15): rosters and the prompt's
	// roster section come from the same source, so they cannot disagree.
	eng.SetCapabilities(in.caps)
	// Ward hosting: bound only when a product gave the recipe a ward
	// provider (08); with none, the engine's "wards" slot stays
	// unbound and its ward tool plane never mounts (05).
	if in.wardProvider != nil {
		eng.SetWardProvider(in.wardProvider)
	}
	eng.SetDepthCap(cfg.Delegation.MaxDepth) // operator's hold on nesting; default 1: root delegates, children never
	eng.SetParallelLimit(cfg.Delegation.MaxParallelChildren)
	// The run path (engine_loop: legacy during the transition, adk after
	// the delegation slice). Unknown values never reach here: Load is strict.
	if err := eng.SetLoop(cfg.EngineLoop); err != nil {
		return fmt.Errorf("engine loop: %w", err)
	}
	// Exact-evidence policy: retain the approved tool result in the model
	// request, then use the context guard rather than silently offloading it.
	// Compaction and skill provisioning stay behind their existing seams.
	kit.catalog = restoreCatalog(db, provStore)
	applyRoutingPolicies(eng, kit.catalog, provStore)
	kit.budget = modelrouting.ModelInputBudget(provStore, kit.catalog)
	eng.SetRunOptions(einoengine.RunOptions{
		InputBudget:       kit.budget,
		ToolResultCap:     0, // exact-evidence policy: legacy cap remains readable
		ProgressiveSkills: cfg.Skills.Injection == config.SkillsProgressive,
	})
	eng.SetHookRunner(&hooks.Runner{Snapshot: reg.Snapshot})
	configureCompactors(eng, provStore, kit.budget, in.paths, cfg.Compaction.Summarizer)
	wireSessionState(eng, db)

	// what the shared recipe may call
	kit.bindWards = func(db *store.Store) {
		eng.SetWardBinder(func(sessionID, ward string) {
			if err := db.SetSessionWard(sessionID, ward); err != nil {
				log.Printf("eino: session %s ward binding %q failed: %v", sessionID, ward, err)
			}
		})
	}
	kit.ensureWard = eng.EnsureWard
	kit.activeWardName = eng.ActiveWardName
	kit.setModelValidator = eng.SetModelProposalValidator
	kit.progressiveSkills = cfg.Skills.Injection == config.SkillsProgressive && cfg.EngineLoop == einoengine.LoopADK
	kit.afterToolsMounted = adoptMCPTools(eng)
	kit.recovery = recoveryRecipe
	kit.dropWard, kit.evictWard, kit.dropSourceIndex = eng.DropWard, eng.EvictWard, eng.DropSourceIndex
	kit.rendersRoster = true // the adapter replaces the persona's roster marker with its live inventory
	return nil
}

// applyRoutingPolicies gives the engine the catalog-derived routing
// policies (the engine half of routing; restoreCatalog is the other).
func applyRoutingPolicies(engine *einoengine.Adapter, catalog *providers.Catalog, store *providers.Store) {
	engine.SetModelProposalValidator(modelrouting.ModelProposalValidator(catalog, store))
	engine.SetPinnedModelPolicy(modelrouting.PinnedModelPolicy(catalog, store))
	engine.SetResolvedLocalModel(modelrouting.ResolvedLocalModel(catalog))
	engine.SetResolvedCloudModel(modelrouting.ResolvedCloudModel(catalog))
	engine.SetResolvedModelTier(func(provider providers.Provider, model string) string {
		tier := modelrouting.ResolvedModelTier(catalog, provider, model)
		if tier != "local" && tier != "cloud" {
			return "unknown"
		}
		return tier
	})
}

// adoptMCPTools gives the engine the live MCP executor's tools and the
// admission check that binds a capability generation before a call.
func adoptMCPTools(eng *einoengine.Adapter) func(x *mcp.Executor) {
	return func(x *mcp.Executor) {
		eng.SetMCPTools(x.Tools)
		eng.SetMCPAdmission(func(snap registry.Snapshot, origins []domain.MCPOrigin, bind func() error) error {
			return x.WithCapabilities(snap.MCPs, origins, bind)
		})
	}
}
