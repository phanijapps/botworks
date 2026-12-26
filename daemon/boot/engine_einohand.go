//go:build einohand

package boot

// The HAND build's engine wiring (23): einohand, mounted on the seam with
// the inputs it can take; the eino-only machinery (evidence review,
// history admission, local-model fallback, restricted admission, the
// compactor, ward hosting) is not run, and the routes that depend on it
// answer unavailable. The eino engine is not compiled into this build.

import (
	"context"
	"fmt"
	"log"
	"sync"

	"zbot/engine/einohand"
	"zbot/shard/engine/hooks"
	"zbot/shard/engine/modelrouting"
	"zbot/zh/domain"
)

// mountEngine constructs einohand, publishes it on the seam slot from the
// root scope (it has no piece of its own: nothing to withdraw at
// shutdown), and fills the kit with what this build has.
func (m *mounts) mountEngine(ctx context.Context, in engineMountInputs, kit *engineKit) error {
	if in.cfg.EngineLoop != "" && in.cfg.EngineLoop != "adk" {
		log.Printf("einohand: engine_loop %q is not read by this build; einohand has one run path", in.cfg.EngineLoop)
	}
	kit.catalog = restoreCatalog(in.db, in.provStore)
	kit.budget = modelrouting.ModelInputBudget(in.provStore, kit.catalog)
	// A budget the router cannot resolve must not become "no guard" (the
	// router's own rule: never a silent clamp): einohand gets a ceiling no
	// request fits, so the run fails before the model is called — said once.
	var budgetOnce sync.Map
	unresolvable := func(providerName, modelID string) {
		if _, seen := budgetOnce.LoadOrStore(providerName+"/"+modelID, true); !seen {
			log.Printf("einohand: no input budget for %s/%s: runs on it will be refused", providerName, modelID)
		}
	}
	eng := einohand.New(einohand.Deps{
		Providers: in.provStore,
		Store:     in.db,
		Bus:       in.bus,
		// the research plane, read per run: builtins never (einohand's
		// rule), memory and knowledge through it, the live MCP executor's
		// tools once the tool plane has mounted
		Tools:    in.caps.ProviderFor(domain.PlaneResearch),
		Snapshot: in.reg.Snapshot,
		Hooks:    &hooks.Runner{Snapshot: in.reg.Snapshot},
		InputBudget: func(providerName, modelID string) int {
			n, err := kit.budget(providerName, modelID)
			if err != nil {
				unresolvable(providerName, modelID)
				return 1 // fail closed: every request exceeds a one-byte ceiling
			}
			return n
		},
	})
	if err := m.publishEngine(eng); err != nil {
		return err
	}
	// no ward hosting until change 20: a session's ward stays bound in the
	// store and its runs proceed unhosted — a valid state (05)
	kit.activeWardName = func(string) string { return "" }
	return nil
}

// publishEngine puts an engine on the seam slot from the root scope — the
// plate's engine piece is eino's; an engine without a piece publishes
// itself here, once, for the daemon's lifetime.
func (m *mounts) publishEngine(eng domain.AgentEngine) error {
	if _, err := m.engine.Provide(m.plate.Root(), eng); err != nil {
		return fmt.Errorf("publish engine on the seam: %w", err)
	}
	return nil
}
